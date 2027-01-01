//go:build integration || bench

package testenv

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"unicode/utf8"
)

const localHost = "127.0.0.1"

type ports struct {
	rpc, api, rpcMetrics, apiMetrics int
}

// Reserve all four together to prevent the OS reissuing a port in the same run.
func allocatePorts() (p ports, err error) {
	for _, port := range []*int{&p.rpc, &p.api, &p.rpcMetrics, &p.apiMetrics} {
		l, listenErr := net.Listen("tcp4", localHost+":0")
		if listenErr != nil {
			return ports{}, listenErr
		}
		defer func() { err = errors.Join(err, l.Close()) }()
		*port = l.Addr().(*net.TCPAddr).Port
	}
	return p, nil
}

func address(port int) string {
	return fmt.Sprintf("%s:%d", localHost, port)
}

type metricsConfig struct {
	Host string
	Port int
	Path string
}

type redisConfig struct{ Host, Type, Pass string }

type rpcConfig struct {
	Name, ListenOn string
	Middlewares    struct{ Stat bool }
	Dependencies   struct {
		MySQL struct{ Endpoint, Database, User, DataSource string }
		Redis struct{ Endpoint string }
	}
	CacheRedis []redisConfig
	Session    struct{ IdleSeconds, AbsoluteSeconds int }
	Analytics  struct{ IPSalt string }
	Retention  struct {
		VisitEventRetentionDays, ShortLinkRetentionDays, DailyStatRetentionDays, CleanupBatchSize int
	}
	Cuckoo     struct{ Capacity int }
	Prometheus metricsConfig
}

type apiConfig struct {
	Name, Host  string
	Port        int
	Middlewares struct{ Log bool }
	LinkRPC     struct {
		Target      string
		Middlewares struct{ Duration bool }
	}
	Auth struct {
		Secret                   string
		TokenTTLSeconds          int
		PublicOrigin, CookiePath string
		AllowInsecureLoopback    bool
	}

	Redis     redisConfig
	RateLimit struct {
		RedirectPerIPPerSecond, LoginPerIPPerMinute int
		TrustedProxies                              []string
	}
	Prometheus metricsConfig
}

type fixtures struct {
	rpc rpcConfig
	api apiConfig
}

func newFixtures(s *Stores, p ports) fixtures {
	// Keep Stat, Log and client Duration disabled. All three can log request bodies.
	var f fixtures
	mysql := &f.rpc.Dependencies.MySQL
	mysql.Endpoint, mysql.Database, mysql.User = s.MySQL.Addr, s.MySQL.DBName, s.MySQL.User
	mysql.DataSource = s.MySQL.FormatDSN()
	f.rpc.Name, f.rpc.ListenOn = "link-rpc-test", address(p.rpc)
	f.rpc.Dependencies.Redis.Endpoint = s.Redis.Addr
	// Both the cache and the code-created subscription use CacheRedis[0].
	redis := redisConfig{Host: s.Redis.Addr, Type: "node", Pass: s.Redis.Password}
	f.rpc.CacheRedis = []redisConfig{redis}
	f.rpc.Analytics.IPSalt = rand.Text()
	retention := &f.rpc.Retention
	retention.VisitEventRetentionDays, retention.ShortLinkRetentionDays = 90, 365
	retention.DailyStatRetentionDays, retention.CleanupBatchSize = 730, 1000
	f.rpc.Cuckoo.Capacity = 1_000_000
	f.rpc.Prometheus = metricsConfig{localHost, p.rpcMetrics, "/metrics/rpc-" + s.RunID}

	f.api.Name, f.api.Host, f.api.Port = "link-api-test", localHost, p.api
	f.api.LinkRPC.Target = f.rpc.ListenOn
	f.api.Auth.Secret, f.api.Auth.TokenTTLSeconds = rand.Text()+rand.Text(), 900
	f.api.Auth.PublicOrigin = "http://" + address(p.api)
	f.api.Auth.CookiePath = "/admin"
	f.api.Auth.AllowInsecureLoopback = true
	f.rpc.Session.IdleSeconds, f.rpc.Session.AbsoluteSeconds = 1800, 28800
	f.api.Redis = redis
	f.api.RateLimit.RedirectPerIPPerSecond, f.api.RateLimit.LoginPerIPPerMinute = 10_000, 10_000
	f.api.RateLimit.TrustedProxies = []string{}
	f.api.Prometheus = metricsConfig{localHost, p.apiMetrics, "/metrics/api-" + s.RunID}
	return f
}

// Check both configurations as a pair before RPC startup can perform writes.
func (f fixtures) validate(s *Stores, p ports) error {
	if s.RunID == "" || s.MySQL == nil || s.MySQL.Passwd == "" || s.Redis.Password == "" {
		return errors.New("missing isolated store identity or credentials")
	}
	seen := make(map[string]bool)
	for _, endpoint := range []string{
		s.MySQL.Addr, s.Redis.Addr, address(p.rpc), address(p.api),
		address(p.rpcMetrics), address(p.apiMetrics),
	} {
		addr, err := netip.ParseAddrPort(endpoint)
		if err != nil || addr.Addr().String() != localHost || addr.Port() == 0 || seen[endpoint] {
			return errors.New("invalid or duplicate loopback endpoint")
		}
		seen[endpoint] = true
	}
	db := f.rpc.Dependencies.MySQL
	if s.MySQL.Net != "tcp" || db.Endpoint != s.MySQL.Addr || db.DataSource != s.MySQL.FormatDSN() ||
		db.Database != s.MySQL.DBName || db.User != s.MySQL.User {
		return errors.New("MySQL readiness or DSN mismatch")
	}
	wantRedis := redisConfig{Host: s.Redis.Addr, Type: "node", Pass: s.Redis.Password}
	if f.rpc.Dependencies.Redis.Endpoint != s.Redis.Addr || len(f.rpc.CacheRedis) != 1 ||
		f.rpc.CacheRedis[0] != wantRedis || f.api.Redis != wantRedis {
		return errors.New("mismatched Redis readiness, cache, subscription or limiter")
	}
	if f.rpc.ListenOn != address(p.rpc) || f.api.LinkRPC.Target != f.rpc.ListenOn ||
		f.api.Host != localHost || f.api.Port != p.api ||
		f.rpc.Prometheus != (metricsConfig{localHost, p.rpcMetrics, "/metrics/rpc-" + s.RunID}) ||
		f.api.Prometheus != (metricsConfig{localHost, p.apiMetrics, "/metrics/api-" + s.RunID}) {
		return errors.New("service or metrics endpoint mismatch")
	}
	if f.api.Middlewares.Log || f.api.LinkRPC.Middlewares.Duration || f.rpc.Middlewares.Stat {
		return errors.New("request content logging enabled")
	}
	if utf8.RuneCountInString(f.api.Auth.Secret) < 32 || f.api.Auth.TokenTTLSeconds <= 0 ||
		f.api.Auth.PublicOrigin != "http://"+address(p.api) || f.api.Auth.CookiePath != "/admin" ||
		!f.api.Auth.AllowInsecureLoopback || f.rpc.Session.IdleSeconds <= 0 ||
		f.rpc.Session.AbsoluteSeconds < f.rpc.Session.IdleSeconds || f.rpc.Analytics.IPSalt == "" {
		return errors.New("invalid authentication or analytics fixture")
	}
	limits := f.api.RateLimit
	if limits.RedirectPerIPPerSecond <= 0 || limits.LoginPerIPPerMinute <= 0 || limits.TrustedProxies == nil {
		return errors.New("invalid rate limit fixture")
	}
	r := f.rpc.Retention
	if r.VisitEventRetentionDays <= 0 || r.ShortLinkRetentionDays <= 0 ||
		r.DailyStatRetentionDays <= 0 || r.CleanupBatchSize <= 0 || f.rpc.Cuckoo.Capacity <= 0 {
		return errors.New("invalid retention or filter fixture")
	}
	return nil
}

// go-zero accepts JSON directly. Check the exact bytes on disk before starting either binary.
func (f fixtures) write(dir string, s *Stores, p ports) error {
	if err := f.validate(s, p); err != nil {
		return err
	}
	for name, cfg := range map[string]any{"link-rpc": f.rpc, "link-api": f.api} {
		data, err := json.Marshal(cfg)
		if err != nil {
			return err
		}
		path := filepath.Join(dir, name+".json")
		if err := os.WriteFile(path, data, 0o600); err != nil {
			return err
		}
		got, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !bytes.Equal(got, data) {
			return fmt.Errorf("%s fixture changed", name)
		}
	}
	return nil
}
