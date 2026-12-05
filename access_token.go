package service

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"os"

	"github.com/api-go/config"
	"github.com/api-go/safe"
	"github.com/api-go/service/credential"
	"github.com/api-go/starter"
)

func compileAccessTokens(conf ServiceConfig) (*map[[32]byte]int, error) {
	tokens := make(map[[32]byte]int, len(conf.AccessTokens)+len(conf.AccessTokenCallers))
	for token, level := range conf.AccessTokens {
		if token != "" && level != nil {
			tokens[sha256.Sum256([]byte(token))] = *level
		}
	}
	aes, _ := currentServiceAES()
	for caller, level := range conf.AccessTokenCallers {
		token, err := credential.Derive(aes, conf.AccessTokenRoot, caller, conf.App)
		if err != nil {
			return nil, fmt.Errorf("configure service access token: %w", err)
		}
		digest := sha256.Sum256(token)
		safe.ZeroMemory(token)
		if _, exists := tokens[digest]; exists {
			return nil, errors.New("duplicate service access token")
		}
		tokens[digest] = level
	}
	return &tokens, nil
}

func init() {
	starter.AddCommand("makekey", "Issue a development service token: makekey <caller-app>", func() {
		if len(os.Args) == 3 && (os.Args[2] == "-h" || os.Args[2] == "--help") {
			fmt.Fprintln(os.Stdout, "Usage: "+os.Args[0]+" makekey <caller-app>")
			return
		}
		if err := runMakeKey(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	})
}

func runMakeKey(args []string) error {
	aes, custom := currentServiceAES()
	if custom {
		return errors.New("makekey is disabled with custom configuration AES; use keys")
	}
	if len(args) != 1 {
		return errors.New("usage: makekey <caller-app>")
	}
	conf := cloneServiceConfig(DefaultServer.Config)
	if err := config.Load(&conf, "service"); err != nil {
		return err
	}
	if _, allowed := conf.AccessTokenCallers[args[0]]; !allowed {
		return errors.New("caller is absent from AccessTokenCallers")
	}
	token, err := credential.Issue(aes, aes, conf.AccessTokenRoot, args[0], conf.App)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(os.Stdout, token)
	return err
}
