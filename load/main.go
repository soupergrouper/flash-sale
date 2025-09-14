package main

import (
	"encoding/json"
	"fmt"
	"math"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

var stps atomic.Int64

func main() {
	rps := 1000.0
	var err error
	rpsCfg := os.Getenv("RPS")
	if rpsCfg != "" {
		rps, err = strconv.ParseFloat(rpsCfg, 64)
		if err != nil {
			fmt.Println("Invalid RPS value:", rpsCfg)
		}
	}
	timeout := int64(60)
	timeoutCfg := os.Getenv("TIMEOUT_SEC")
	if timeoutCfg != "" {
		timeout, err = strconv.ParseInt(timeoutCfg, 10, 0)
		if err != nil {
			fmt.Println("Invalid TIMEOUT_SEC value:", timeoutCfg)
		}
	}

	httpCl := &http.Client{Timeout: 100_000 * time.Millisecond}

	flashSaleUrl := os.Getenv("FLASHSALE_URL")
	if flashSaleUrl == "" {
		flashSaleUrl = "http://localhost:8080"
	}

	soldOutC := make(chan bool)
	concurrency := runtime.NumCPU()

	printLogo()
	fmt.Printf("Starting flash-sale load test. RPS: %v, concurrency: %v, timeout sec: %v\n", rps, concurrency, timeout)
	start := time.Now()
	wg := sync.WaitGroup{}
	wg.Add(concurrency)
	for i := 0; i < concurrency; i++ {
		go func() {
			defer wg.Done()
			startWorker(httpCl, flashSaleUrl, soldOutC, rps/float64(concurrency), time.Duration(timeout)*time.Second)
		}()
	}
	wg.Wait()
	elapsed := time.Since(start)

	fmt.Printf("Successfull transactions per second: %v", float64(stps.Load())/math.Max(elapsed.Seconds(), 1.0))
}

func startWorker(httpCl *http.Client, flashSaleUrl string, soldOutC chan bool, rps float64, timeout time.Duration) {
	currentItemID := fmt.Sprintf("item_%s", time.Now().UTC().Format("2006_01_02_15"))

	interval := time.Duration(float64(time.Second) / rps)

	ticker := time.NewTicker(interval)
	timeoutTimer := time.NewTimer(timeout)
	for {
		select {
		case <-ticker.C:
			go userFlow(httpCl, strconv.Itoa(rand.Int()%10_000), currentItemID, flashSaleUrl, soldOutC)
		case <-soldOutC:
			return
		case <-timeoutTimer.C:
			return
		}
	}
}

func userFlow(httpCl *http.Client, userID, itemID, flashSaleUrl string, soldOutC chan bool) {
	params := url.Values{}
	params.Add("item_id", itemID)
	params.Add("user_id", userID)

	checkoutResp, err := httpCl.Post(flashSaleUrl+"/checkout?"+params.Encode(), "application/json", nil)
	if err != nil {
		return
	}
	if checkoutResp.StatusCode != 200 {
		return
	}
	defer checkoutResp.Body.Close()

	checkoutRespM := make(map[string]string, 1)
	err = json.NewDecoder(checkoutResp.Body).Decode(&checkoutRespM)
	if err != nil {
		return
	}

	code := checkoutRespM["code"]
	if code == "" {
		return
	}

	params = url.Values{}
	params.Add("code", code)

	resp, err := httpCl.Post(flashSaleUrl+"/purchase?"+params.Encode(), "application/json", nil)
	if err != nil {
		return
	}

	respM := make(map[string]string, 1)
	err = json.NewDecoder(resp.Body).Decode(&respM)
	if err != nil {
		return
	}

	status := respM["status"]
	if status == "sold_out" {
		soldOutC <- true
		return
	}
	if status == "ok" {
		stps.Add(1)
	}
}

func printLogo() {
	fmt.Print(`
-----------------------------
-----------------------------
--------------------=+=------
-----#####------=#######-----
------*##########+#####------
--------############=--------
--------*#-=###--+#+---------
---------#+*###--+#----------
---------#########*----------
---------#########=----------
---------+#+---##+-----------
----------*----#=------------
------------+=---------------
-----------------------------
-----------------------------
`)
}
