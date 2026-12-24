package dbutil

import (
	"errors"
	"fmt"
	"net/url"
	"strconv"

	"github.com/go-redis/redis/v8"
)

// OpenRedis returns a client for a redis:// URL, which may carry a username
// and password.
func OpenRedis(v string) (*redis.Client, error) {
	opts, err := getRedisOpts(v)
	if err != nil {
		return nil, err
	}
	redisClient := redis.NewClient(opts)
	return redisClient, nil
}

func getRedisOpts(v string) (*redis.Options, error) {
	a, err := url.Parse(v)
	if err != nil {
		// A *url.Error quotes the whole URL, password included, so keep only
		// its cause.
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			err = urlErr.Err
		}
		return nil, fmt.Errorf("invalid redis URL: %w", err)
	}
	if a.Scheme != "redis" {
		return nil, errors.New("redis URL must begin with redis://")
	}
	port := a.Port()
	if port == "" {
		port = "6379"
	}
	addr := fmt.Sprintf("%s:%s", a.Hostname(), port)
	dbNo := 0
	if len(a.Path) > 0 {
		var err error
		f := a.Path[1:len(a.Path)]
		dbNo, err = strconv.Atoi(f)
		if err != nil {
			return nil, err
		}
	}
	opts := &redis.Options{Addr: addr, DB: dbNo, PoolSize: 50, MinIdleConns: 5}
	if a.User != nil {
		opts.Username = a.User.Username()
		opts.Password, _ = a.User.Password()
	}
	return opts, nil
}
