// SPDX-FileCopyrightText: 2026 Michael Abramovich
//
// SPDX-License-Identifier: BUSL-1.1

// Command admin is the operator's tool for what has to exist before anyone
// can sign in.
//
//	admin user set <username> [--email <email>] [--display-name <name>] [--role <product>=<role>]...
//
// `user set` gives the user in the platform tenant the password read from
// the first line of standard input and the roles named, creating the user
// when there is none, and lets a suspended one back in. It is how the first
// administrator is made, and how a locked-out one gets back in. A new user
// needs an email. A product is known once backplane has run with its
// client in the cartridges.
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
	"github.com/aurelion-solutions/backplane/internal/inventory/oauth_clients"
	"github.com/aurelion-solutions/backplane/internal/inventory/sessions"
	"github.com/aurelion-solutions/backplane/internal/platform/secretmanagers"
	"github.com/google/uuid"
	"github.com/joho/godotenv"
)

// platformTenant is the tenant pdp signs people in to (pdp's devTenant).
var platformTenant = uuid.MustParse("00000000-0000-0000-0000-000000000001")

const usage = "usage: admin user set <username> [--email <email>] [--display-name <name>] [--role <product>=<role>]... < password"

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
	roles := map[string]string{}
	fs.Func("role", "role in a product, <product>=<role>; may be repeated", func(v string) error {
		product, role, ok := strings.Cut(v, "=")
		if !ok || product == "" || role == "" {
			return errors.New("want <product>=<role>")
		}
		roles[product] = role
		return nil
	})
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

	people := directory_users.NewService(directory_users.Deps{
		Repo:         directory_users.NewRepository(),
		InTx:         directory_users.BunTx(db),
		Products:     oauth_clients.NewRoles(directory_users.ErrUnknownClient),
		Sessions:     sessions.NewRepository(),
		HashPassword: auth_password.HashPassword,
		Log:          log,
	})
	created, err := setUser(ctx, people, directory_users.CreatePayload{
		Username: username, Email: *email, DisplayName: *displayName, Password: password, Roles: roles,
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

// setUser makes the person as spec says, or gives the one who signs in with
// spec.Username the password and whatever else spec names; it reports
// whether the user was created.
func setUser(ctx context.Context, people *directory_users.Service, spec directory_users.CreatePayload) (bool, error) {
	if spec.Username == "" {
		return false, errors.New("username is empty")
	}
	u, err := people.ByLogin(ctx, platformTenant, spec.Username)
	if errors.Is(err, directory_users.ErrNotFound) {
		if _, err := people.Create(ctx, platformTenant, spec); err != nil {
			return false, fmt.Errorf("create user: %w", err)
		}
		return true, nil
	}
	if err != nil {
		return false, fmt.Errorf("look up user: %w", err)
	}
	suspended := false
	patch := directory_users.PatchPayload{Password: &spec.Password, Suspended: &suspended}
	if spec.Email != "" {
		patch.Email = &spec.Email
	}
	if spec.DisplayName != "" {
		patch.DisplayName = &spec.DisplayName
	}
	if _, err := people.Update(ctx, platformTenant, u.ID, patch); err != nil {
		return false, fmt.Errorf("update user: %w", err)
	}
	for product, role := range spec.Roles {
		if _, err := people.SetRole(ctx, platformTenant, u.ID, product, role); err != nil {
			return false, fmt.Errorf("give role: %w", err)
		}
	}
	return false, nil
}
