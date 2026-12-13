package service

import (
	"context"
	"net/url"
	"os"

	"github.com/api-go/log"
	"github.com/api-go/log/collector"
	"github.com/api-go/safe"
)

func startLogCollection(ctx context.Context, app string) {
	address := os.Getenv("LOG_COLLECTOR_URL")
	if address == "" {
		return
	}
	endpoint, err := url.Parse(address)
	token := os.Getenv("LOG_COLLECTOR_TOKEN")
	if appName := os.Getenv("LOG_COLLECTOR_APP"); appName != "" {
		app = appName
	}
	if err != nil || endpoint.Host == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" || (endpoint.Scheme != "http" && endpoint.Scheme != "https") || token == "" || app == "" {
		log.Warning("invalid log collector configuration")
		return
	}
	conf := log.DefaultConfig()
	go func() {
		secret := safe.NewSafeBufAndErase([]byte(token))
		defer secret.Close()
		client := collector.Client{URL: address, Token: secret}
		client.Run(ctx, app, conf)
	}()
}
