-- +goose Up
ALTER TABLE devices ADD COLUMN device_label TEXT NOT NULL DEFAULT ''
    CHECK (octet_length(device_label) <= 100 AND device_label !~ '[[:cntrl:]]');

-- +goose Down
ALTER TABLE devices DROP COLUMN device_label;
