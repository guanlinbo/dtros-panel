package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"time"

	"dtros.panel/backend/internal/auth"
	"dtros.panel/backend/internal/platform/config"
	"dtros.panel/backend/internal/platform/database"
	"dtros.panel/backend/internal/platform/keys"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "admin creation failed: check configuration, unique email, role and current TOTP")
		os.Exit(1)
	}
}

func run() error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	c, err := config.Load()
	if err != nil {
		return err
	}
	k, err := keys.Parse(c.AuthKeys)
	if err != nil {
		return err
	}
	var in auth.Provision
	d := json.NewDecoder(io.LimitReader(os.Stdin, 8192))
	d.DisallowUnknownFields()
	if err = d.Decode(&in); err != nil {
		return err
	}
	pool, err := database.Open(ctx, c)
	if err != nil {
		return err
	}
	defer pool.Close()
	id, err := auth.New(pool, auth.Options{Keys: k}).ProvisionAdmin(ctx, in)
	if err != nil {
		return err
	}
	fmt.Println(id.String())
	return nil
}
