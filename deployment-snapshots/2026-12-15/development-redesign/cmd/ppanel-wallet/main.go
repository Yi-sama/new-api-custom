// ppanel-wallet is a standalone bridge. It never runs NewAPI's InitDB, core
// migrations or HTTP router. The host owns both upstreams and TLS termination.
package bridge

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"time"

	"github.com/QuantumNous/new-api/cmd/ppanel-wallet/escrow"
	"github.com/QuantumNous/new-api/cmd/ppanel-wallet/ledger"
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/go-redis/redis/v8"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type Config struct {
	Listen         string `json:"listen"`
	PPanelDSN      string `json:"ppanel_dsn"`
	NewAPIDSN      string `json:"newapi_dsn"`
	NewAPIOrigin   string `json:"newapi_origin"`
	VPNOrigin      string `json:"vpn_origin"`
	PPanelUpstream string `json:"ppanel_upstream"`
	NewAPIUpstream string `json:"newapi_upstream"`
	RedisURL       string `json:"redis_url"`
	PPanelRedisURL string `json:"ppanel_redis_url"`
}

func LoadConfig(filename string) (Config, error) {
	c := Config{
		Listen: "127.0.0.1:32855", NewAPIOrigin: "https://api.yisama.asia",
		VPNOrigin: "https://vpn.yisama.asia", PPanelUpstream: "http://127.0.0.1:32853",
		NewAPIUpstream: "http://127.0.0.1:32794",
	}
	f, err := os.Open(filename)
	if err != nil {
		return c, errors.New("cannot open bridge configuration")
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 65536 {
		return c, errors.New("configuration must be a regular file of at most 64 KiB")
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		return c, errors.New("configuration permissions must be 0600")
	}
	data, err := io.ReadAll(io.LimitReader(f, 65537))
	if err != nil || common.Unmarshal(data, &c) != nil {
		return c, errors.New("invalid configuration JSON")
	}
	// Decode through the shared wrapper as well; Unmarshal above rejects any
	// trailing JSON values that a one-value decoder would otherwise ignore.
	if err := common.DecodeJson(bytes.NewReader(data), &c); err != nil {
		return c, errors.New("invalid configuration JSON")
	}
	return c, c.validate()
}

func (c Config) validate() error {
	host, _, err := net.SplitHostPort(c.Listen)
	if err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
		return errors.New("listen must be a loopback IP and port")
	}
	if c.PPanelDSN == "" || c.NewAPIDSN == "" {
		return errors.New("ppanel_dsn and newapi_dsn are required")
	}
	for _, origin := range []string{c.VPNOrigin, c.NewAPIOrigin} {
		u, err := url.Parse(origin)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil ||
			u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
			return errors.New("origins must be exact HTTPS origins without a trailing slash")
		}
	}
	if c.VPNOrigin == c.NewAPIOrigin {
		return errors.New("VPN and NewAPI origins must differ")
	}
	for _, upstream := range []string{c.PPanelUpstream, c.NewAPIUpstream} {
		u, err := url.Parse(upstream)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
			u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
			return errors.New("upstreams must be HTTP origins without credentials")
		}
	}
	return nil
}

// nativeAdapter checks the deployed binary, not just this checkout, before
// every financial write. A failed check never disables Redis or downgrades.
type nativeAdapter struct {
	service *ledger.Service
	remote  *upstreams
	guard   func(context.Context) error
}

func (n *nativeAdapter) authority(ctx context.Context) error {
	if n.guard != nil {
		if err := n.guard(ctx); err != nil {
			return errors.New("bridge singleton connection lost")
		}
	}
	var response struct {
		Success bool `json:"success"`
		Data    struct {
			Authority string `json:"wallet_authority"`
		} `json:"data"`
	}
	if err := n.remote.get(ctx, false, "/api/status", "", &response); err != nil ||
		!response.Success || response.Data.Authority != "database-v1" {
		return errors.New("NewAPI database-v1 wallet authority is not confirmed")
	}
	return nil
}

func (n *nativeAdapter) Reserve(id string, user int, quota int64) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := n.authority(ctx); err != nil {
		return err
	}
	_, err := n.service.Reserve(id, user, quota)
	return err
}

func (n *nativeAdapter) Finish(id string, user int, actual int64) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := n.authority(ctx); err != nil {
		return err
	}
	_, err := n.service.Finish(id, user, actual)
	return err
}

func (n *nativeAdapter) Available(user int) (int64, error) {
	b, err := n.service.GetBalance(user)
	return b.AvailableQuota, err
}

func openDatabase(dsn string) (*gorm.DB, error) {
	settings, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, errors.New("invalid PostgreSQL connection configuration")
	}
	settings.ConnectTimeout = 10 * time.Second
	settings.RuntimeParams["statement_timeout"] = "15000"
	settings.RuntimeParams["lock_timeout"] = "5000"
	settings.RuntimeParams["idle_in_transaction_session_timeout"] = "30000"
	settings.RuntimeParams["application_name"] = "ppanel-wallet"
	pool := stdlib.OpenDB(*settings)
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: pool}), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent), DisableAutomaticPing: true,
	})
	if err != nil {
		pool.Close()
		return nil, errors.New("cannot open PostgreSQL database")
	}
	pool.SetMaxOpenConns(6)
	pool.SetMaxIdleConns(6)
	pool.SetConnMaxLifetime(30 * time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := pool.PingContext(ctx); err != nil {
		pool.Close()
		return nil, errors.New("cannot reach PostgreSQL database")
	}
	return db, nil
}

const singletonKey int64 = 0x505057414c4c4554

func acquireSingleton(ctx context.Context, db *gorm.DB) (*sql.Conn, error) {
	pool, err := db.DB()
	if err != nil {
		return nil, err
	}
	conn, err := pool.Conn(ctx)
	if err != nil {
		return nil, errors.New("cannot pin singleton connection")
	}
	var acquired bool
	if err := conn.QueryRowContext(ctx, "SELECT pg_try_advisory_lock($1)", singletonKey).Scan(&acquired); err != nil || !acquired {
		conn.Close()
		return nil, errors.New("another bridge owns this PPanel database or advisory locking failed")
	}
	return conn, nil
}

type WalletBoundary = escrow.WalletBoundary

// LoginProvider uses the caller's transaction to create an ordinary native
// account, or validate an existing immutable binding, and mint its session.
type LoginProvider func(ctx context.Context, tx *gorm.DB, newapiID int, existingPPID int64) (ppID int64, token string, err error)

type BillingModeProvider func(ctx context.Context, tx *gorm.DB, ppID int64, mode string) (afterCommit func() error, err error)

func Run(ctx context.Context, cfg Config, boundary WalletBoundary, login LoginProvider, billing ...BillingModeProvider) error {
	if boundary == nil {
		return errors.New("native PPanel wallet boundary is required")
	}
	if login == nil {
		return errors.New("native PPanel login provider is required")
	}
	ppDB, err := openDatabase(cfg.PPanelDSN)
	if err != nil {
		return err
	}
	ppPool, _ := ppDB.DB()
	defer ppPool.Close()
	startCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	conn, err := acquireSingleton(startCtx, ppDB)
	cancel()
	if err != nil {
		return err
	}
	// Closing a pinned database/sql Conn can return it to the pool. Explicitly
	// release this session lock only after HTTP and worker shutdown completes.
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_, _ = conn.ExecContext(unlockCtx, "SELECT pg_advisory_unlock($1)", singletonKey)
		_ = conn.Close()
	}()
	nativeDB, err := openDatabase(cfg.NewAPIDSN)
	if err != nil {
		return err
	}
	nativePool, _ := nativeDB.DB()
	defer nativePool.Close()
	common.SetMainDatabaseType(common.DatabaseTypePostgreSQL)
	model.DB = nativeDB
	common.RedisEnabled = false
	if cfg.RedisURL != "" {
		options, err := redis.ParseURL(cfg.RedisURL)
		if err != nil {
			return errors.New("invalid redis_url")
		}
		options.PoolSize = 6
		common.RDB = redis.NewClient(options)
		defer common.RDB.Close()
		pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		err = common.RDB.Ping(pingCtx).Err()
		cancel()
		if err != nil {
			return errors.New("cannot reach configured Redis")
		}
		common.RedisEnabled = true
	}
	if err := ledger.Initialize(nativeDB); err != nil {
		return errors.New("cannot initialize native ledger audit table")
	}
	service, err := ledger.New(nativeDB)
	if err != nil {
		return errors.New("cannot attach native wallet ledger")
	}
	remote := newUpstreams(cfg)
	native := &nativeAdapter{service: service, remote: remote, guard: conn.PingContext}
	coordinator := escrow.New(ppDB, native)
	coordinator.SetWalletBoundary(boundary)
	if err := coordinator.Init(); err != nil {
		return errors.New("cannot initialize escrow metadata")
	}
	bridge, err := newBridge(cfg, ppDB, coordinator, native, remote)
	if err != nil {
		return errors.New("cannot initialize bridge metadata")
	}
	bridge.login = login
	if len(billing) == 1 {
		bridge.billingMode = billing[0]
	}
	bridge.readBalance = service.GetBalance
	server := &http.Server{
		Addr: cfg.Listen, Handler: bridge, ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 15 * time.Second, WriteTimeout: 60 * time.Second,
		IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10,
		ErrorLog: log.New(io.Discard, "", 0),
	}
	workCtx, stop := context.WithCancel(ctx)
	defer stop()
	workerDone := make(chan struct{})
	fatal := make(chan error, 2)
	go func() {
		defer close(workerDone)
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-workCtx.Done():
				return
			case <-ticker.C:
				pingCtx, cancel := context.WithTimeout(workCtx, 3*time.Second)
				err := conn.PingContext(pingCtx)
				cancel()
				if err != nil {
					fatal <- errors.New("singleton connection lost; bridge stopped")
					return
				}
				bridge.recoverWallets(workCtx)
			}
		}
	}()
	go func() {
		if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			fatal <- errors.New("bridge HTTP listener failed")
		}
	}()
	var result error
	select {
	case <-ctx.Done():
	case result = <-fatal:
	}
	stop()
	shutdownCtx, finish := context.WithTimeout(context.Background(), 65*time.Second)
	defer finish()
	if err := server.Shutdown(shutdownCtx); err != nil {
		_ = server.Close()
		result = errors.New("bridge HTTP shutdown timed out")
	}
	<-workerDone
	return result
}
