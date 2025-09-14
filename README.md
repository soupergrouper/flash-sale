# Flash-sale

### Description
Flash-sale service implements a sale flow that sells 10K items every hour.

### Dependencies
- Redis
- Postgres

### Implementation
The main focus of the implementation is performance and avoiding race-conditions.
The flow relies heavily on Redis Lua scripting to achieve atomicity.

In the `checkout` step, a code is generated for user, and the checkout is persisted asynchronously to Postgres using Redis streams. The checkout step doesn't check item availability, therefore the code doesn't guarantee a purchase. This step is idempotent - as long as the user has a code which is not consumed yet, the checkout handler returns the same code.

In the `purchase` step, the user applies the obtained code in an attempt to purchase the item. All necessary checks are performed atomically in a Lua script. The checks include the code data correctness, the user item limit, etc. 

### Run
To run the service, use the following command:
```
make run-all
```

It runs the service along with all dependencies. Requires a running Docker daemon.

### Test
To run unit/integration tests:

```
make test
```

To run end-to-end (API) tests:

```
make e2e
```

To run a load test:

```
make load RPS=<RPS> TIMEOUT_SEC=<TIMEOUT_SEC>
```

where `RPS` is a number of requests per second, and `TIMEOUT_SEC` is a timeout value in seconds.


In local load tests the service successfully handles ~7K RPS.


### Limitations and improvements
There are some limitations of the services, such as hard-coded values for flash-sale parameters; reliance on the current time when generating the sale and item IDs (which can also lead to flaky tests), the sale seeding mechanism, etc.

The list of possible improvements include:
- switching to Redis cluster. To make the service cluster-ready it's enough to use Redis hash tags for the sale ID wherever this value is stored in keys. Sending to the checkout stream should be outside the main checkout script in this case.
- paritioning the checkouts Postgres table
- adding a simple check for a code uniqueness (there is a TODO in the code)
- etc.