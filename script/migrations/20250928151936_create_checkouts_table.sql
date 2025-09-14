-- +goose Up
-- +goose StatementBegin
CREATE TABLE checkouts
(
    id         BIGSERIAL    NOT NULL,
    sale_id    VARCHAR(255) NOT NULL,
    user_id    VARCHAR(255) NOT NULL,
    item_id    VARCHAR(255) NOT NULL,
    code       TEXT         NOT NULL,
    created_at TIMESTAMPTZ  NOT NULL
);

ALTER TABLE checkouts ADD CONSTRAINT checkouts_sale_id_code_uniq UNIQUE (sale_id, code);
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS checkouts;
-- +goose StatementEnd
