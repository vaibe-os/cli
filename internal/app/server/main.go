package server

import (
	"context"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/urfave/cli/v3"

	"vaibe-os/cli/internal/adapters/api"
	"vaibe-os/cli/internal/adapters/repository"
	"vaibe-os/cli/internal/drivers/teamgit"
	"vaibe-os/cli/internal/usecase/exchange"
)

func Main(c context.Context, cmd *cli.Command) error {
	key, e := hex.DecodeString(os.Getenv("VAIBE_SERVER_KEY"))
	if e != nil || len(key) != 32 {
		return errors.New("set VAIBE_SERVER_KEY to 32 random bytes in hex")
	}
	host, e := teamgit.NewHost(os.Getenv("VAIBE_GITLAB"), os.Getenv("VAIBE_GITLAB_TOKEN"))
	if e != nil {
		return e
	}
	root, e := filepath.Abs(cmd.String("data"))
	if e != nil {
		return e
	}
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		return errors.New("set DATABASE_URL and apply the PostgreSQL migrations")
	}
	pool, e := pgxpool.New(c, dsn)
	if e != nil {
		return errors.New("invalid database configuration")
	}
	defer pool.Close()
	store, e := repository.NewExchange(pool, key)
	if e != nil {
		return e
	}
	svc := exchange.Service{Host: host, Copies: &teamgit.Copies{Root: root, Host: host}, Store: store, ReadOnly: cmd.Bool("recovery")}
	srv := &http.Server{Addr: cmd.String("listen"), Handler: api.New(svc), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 65 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
	done := make(chan error, 1)
	go func() { done <- srv.ListenAndServe() }()
	select {
	case e := <-done:
		return e
	case <-c.Done():
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if e := srv.Shutdown(ctx); e != nil {
			_ = srv.Close()
			return e
		}
		<-done
		return nil
	}
}
