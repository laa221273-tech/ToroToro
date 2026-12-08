package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"torotoro/internal/adminauth"
	"torotoro/internal/config"
	"torotoro/internal/database"

	"github.com/jackc/pgx/v5/pgconn"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) != 2 {
		return errors.New("usage: admin-account LOGIN (reads the password from standard input)")
	}
	login, valid := adminauth.NormalizeLogin(os.Args[1])
	if !valid {
		return errors.New("use a login of 3 to 80 Latin letters, digits or . _ @ + -")
	}
	input, err := io.ReadAll(io.LimitReader(os.Stdin, adminauth.MaxPasswordLength+3))
	if err != nil {
		return fmt.Errorf("read password: %w", err)
	}
	password := strings.TrimSuffix(strings.TrimSuffix(string(input), "\n"), "\r")
	if strings.ContainsAny(password, "\r\n") {
		return errors.New("supply one password on standard input")
	}
	hash, err := adminauth.HashPassword(password)
	if err != nil {
		return err
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, err := database.Open(ctx, config.Load().DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, "INSERT INTO admin_accounts (username, password_hash) VALUES ($1, $2)", login, hash); err != nil {
		var dbErr *pgconn.PgError
		if errors.As(err, &dbErr) && dbErr.Code == "23505" {
			return errors.New("an administrator with this login already exists")
		}
		return fmt.Errorf("create administrator: %w", err)
	}
	fmt.Println("Administrator created.")
	return nil
}
