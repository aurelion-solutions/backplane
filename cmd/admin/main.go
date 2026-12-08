// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Command admin is the operator's tool for what has to exist before anyone
// can sign in.
//
//	admin user set <username> [--email <email>] [--display-name <name>]
//
// `user set` gives the user in the platform tenant the password read from
// the first line of standard input, creating the user when there is none,
// and makes the user active. It is how the first administrator is made, and
// how a locked-out one gets back in.
//
// Reads the same secret store as backplane; see internal/platform/
// secretmanagers.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/aurelion-solutions/backplane/internal/core/config"
	"github.com/aurelion-solutions/backplane/internal/core/logger"
	"github.com/aurelion-solutions/backplane/internal/core/postgres"
	"github.com/aurelion-solutions/backplane/internal/engines/auth_password"
	"github.com/aurelion-solutions/backplane/internal/inventory/directory_users"
	"github.com/aurelion-solutions/backplane/internal/platform/secretmanagers"
	"github.com/google/uuid"
	"github.com/joho/godotenv"
	"github.com/uptrace/bun"
)

// platformTenant is the tenant pdp signs people in to (pdp's devTenant).
var platformTenant = uuid.MustParse("00000000-0000-0000-0000-000000000001")

const usage = "usage: admin user set <username> [--email <email>] [--display-name <name>] < password"

func main() {
	log := logger.New(os.Stderr, "info")
	if err := run(os.Args[1:], os.Stdin, log); err != nil {
		log.Error("admin failed", slog.Any("err", err))
		os.Exit(1)
	}
}

func run(args []string, stdin io.Reader, log *slog.Logger) error {
	if len(args) < 3 || args[0] != "user" || args[1] != "set" {
		return errors.New(usage)
	}
	username := strings.TrimSpace(args[2])
	fs := flag.NewFlagSet("user set", flag.ContinueOnError)
	email := fs.String("email", "", "email address")
	displayName := fs.String("display-name", "", "name shown to people")
	if err := fs.Parse(args[3:]); err != nil {
		return fmt.Errorf("%w\n%s", err, usage)
	}
	password, err := readPassword(stdin)
	if err != nil {
		return err
	}

	_ = godotenv.Load()
	sm, err := secretmanagers.FromEnv()
	if err != nil {
		return err
	}
	settings, err := config.Load(sm)
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	db, err := postgres.New(ctx, postgres.Config{DSN: settings.Postgres.DSN(), Debug: settings.App.Debug})
	if err != nil {
		return err
	}
	defer func() { _ = db.Close() }()

	created, err := setUser(ctx, db, directory_users.NewRepository(), userSpec{
		Username: username, Email: *email, DisplayName: *displayName, Password: password,
	})
	if err != nil {
		return err
	}
	if created {
		log.Info("user created", slog.String("username", username))
	} else {
		log.Info("password replaced, user active", slog.String("username", username))
	}
	return nil
}

func readPassword(r io.Reader) (string, error) {
	line, err := bufio.NewReader(r).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("read password: %w", err)
	}
	password := strings.TrimRight(line, "\r\n")
	if len(password) < 12 {
		return "", errors.New("the password on standard input must be at least 12 characters")
	}
	return password, nil
}

type userSpec struct {
	Username    string
	Email       string
	DisplayName string
	Password    string
}

// setUser gives spec.Username the password, creating the user when absent;
// it reports whether the user was created.
func setUser(ctx context.Context, db bun.IDB, repo directory_users.Repository, spec userSpec) (bool, error) {
	if spec.Username == "" {
		return false, errors.New("username is empty")
	}
	hash, err := auth_password.HashPassword(spec.Password)
	if err != nil {
		return false, fmt.Errorf("hash password: %w", err)
	}
	u, err := repo.GetByUsername(ctx, db, platformTenant, spec.Username)
	switch {
	case errors.Is(err, directory_users.ErrNotFound):
		err = repo.Create(ctx, db, &directory_users.DirectoryUser{
			TenantID:     platformTenant,
			Username:     spec.Username,
			Email:        spec.Email,
			DisplayName:  spec.DisplayName,
			PasswordHash: hash,
			Status:       directory_users.StatusActive,
		})
		if err != nil {
			return false, fmt.Errorf("create user: %w", err)
		}
		return true, nil
	case err != nil:
		return false, fmt.Errorf("look up user: %w", err)
	}
	if err := repo.SetCredential(ctx, db, u.ID, hash); err != nil {
		return false, fmt.Errorf("set password: %w", err)
	}
	return false, nil
}
