package main

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config is read from environment variables only; the service keeps no other state.
type Config struct {
	ListenAddr      string        // LISTEN_ADDR, default ":8080"
	BasePath        string        // BASE_PATH, e.g. "/feed" when served under https://todo.example.com/feed
	TududiURL       string        // TUDUDI_URL, API base the proxy talks to (can be an in-cluster URL)
	TududiPublicURL string        // TUDUDI_PUBLIC_URL, used for "open task" links in events; defaults to TUDUDI_URL
	PublicURL       string        // PUBLIC_URL, origin used in generated links; empty = taken from the browser
	EncryptionKey   string        // ENCRYPTION_KEY, at least 32 characters (e.g. `openssl rand -hex 32`)
	DefaultWeeks    int           // DEFAULT_WEEKS, default 4
	MaxWeeks        int           // MAX_WEEKS, default 52
	DefaultTZ       string        // DEFAULT_TZ, used when the tududi profile has no timezone; default "UTC"
	EventMinutes    int           // EVENT_MINUTES, length of timed events without an estimate; default 30
	CacheTTL        time.Duration // CACHE_TTL, Cache-Control max-age for feeds; default 5m
	RequestTimeout  time.Duration // REQUEST_TIMEOUT, timeout for calls to tududi; default 20s
}

func LoadConfig() (Config, error) {
	c := Config{
		ListenAddr:      env("LISTEN_ADDR", ":8080"),
		BasePath:        strings.TrimRight(env("BASE_PATH", ""), "/"),
		TududiURL:       strings.TrimRight(os.Getenv("TUDUDI_URL"), "/"),
		TududiPublicURL: strings.TrimRight(os.Getenv("TUDUDI_PUBLIC_URL"), "/"),
		PublicURL:       strings.TrimRight(os.Getenv("PUBLIC_URL"), "/"),
		EncryptionKey:   os.Getenv("ENCRYPTION_KEY"),
		DefaultTZ:       env("DEFAULT_TZ", "UTC"),
	}
	var errs []error
	var err error
	if c.DefaultWeeks, err = envInt("DEFAULT_WEEKS", 4); err != nil {
		errs = append(errs, err)
	}
	if c.MaxWeeks, err = envInt("MAX_WEEKS", 52); err != nil {
		errs = append(errs, err)
	}
	if c.EventMinutes, err = envInt("EVENT_MINUTES", 30); err != nil {
		errs = append(errs, err)
	}
	if c.CacheTTL, err = envDuration("CACHE_TTL", 5*time.Minute); err != nil {
		errs = append(errs, err)
	}
	if c.RequestTimeout, err = envDuration("REQUEST_TIMEOUT", 20*time.Second); err != nil {
		errs = append(errs, err)
	}

	if c.TududiURL == "" {
		errs = append(errs, errors.New("TUDUDI_URL is required"))
	} else if u, err := url.Parse(c.TududiURL); err != nil || u.Scheme == "" || u.Host == "" {
		errs = append(errs, fmt.Errorf("TUDUDI_URL %q is not an absolute URL", c.TududiURL))
	}
	if c.TududiPublicURL == "" {
		c.TududiPublicURL = c.TududiURL
	}
	if len(c.EncryptionKey) < 32 {
		errs = append(errs, errors.New("ENCRYPTION_KEY must be at least 32 characters (try `openssl rand -hex 32`)"))
	}
	if c.BasePath != "" && !strings.HasPrefix(c.BasePath, "/") {
		c.BasePath = "/" + c.BasePath
	}
	if c.MaxWeeks < 1 {
		c.MaxWeeks = 1
	}
	c.DefaultWeeks = clamp(c.DefaultWeeks, 1, c.MaxWeeks)
	if c.EventMinutes < 1 {
		c.EventMinutes = 30
	}
	if _, err := time.LoadLocation(c.DefaultTZ); err != nil {
		errs = append(errs, fmt.Errorf("DEFAULT_TZ: %w", err))
	}
	return c, errors.Join(errs...)
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envInt(key string, def int) (int, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return def, fmt.Errorf("%s: %q is not a number", key, v)
	}
	return n, nil
}

func envDuration(key string, def time.Duration) (time.Duration, error) {
	v := strings.TrimSpace(os.Getenv(key))
	if v == "" {
		return def, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return def, fmt.Errorf("%s: %q is not a duration (e.g. 5m, 30s)", key, v)
	}
	return d, nil
}

func clamp(n, lo, hi int) int {
	if n < lo {
		return lo
	}
	if n > hi {
		return hi
	}
	return n
}
