package cache

import (
	"context"
	"net"
	"time"

	"github.com/valkey-io/valkey-go"
)

func Connect(ctx context.Context, address string) (valkey.Client, error) {
	client, err := valkey.NewClient(valkey.ClientOption{InitAddress: []string{address}, Dialer: net.Dialer{Timeout: time.Second}, ForceSingleClient: true})
	if err != nil {
		return nil, err
	}
	probe, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	if err = client.Do(probe, client.B().Ping().Build()).Error(); err != nil {
		client.Close()
		return nil, err
	}
	return client, nil
}
