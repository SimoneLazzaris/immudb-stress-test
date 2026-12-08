/*
Copyright 2019-2026 vChain, Inc.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

	http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// Package stress holds the flags, connection and data generation shared by the stress tools.
package stress

import (
	"context"
	"errors"
	"flag"
	"math/rand/v2"

	immuclient "github.com/codenotary/immudb/pkg/client"
)

type Config struct {
	Addr      string
	Port      int
	Username  string
	Password  string
	DBName    string
	BatchNum  int
	BatchSize int

	ServerSigningPubKey string
	MTLs                bool
	MTLsServername      string
	MTLsCert            string
	MTLsPkey            string
	MTLsCA              string
	TLSKeyExchange      string
}

// RegisterFlags binds the common flags to cfg; call flag.Parse afterwards.
func RegisterFlags(cfg *Config) {
	flag.StringVar(&cfg.Addr, "addr", "127.0.0.1", "IP address of immudb server")
	flag.IntVar(&cfg.Port, "port", 3322, "Port number of immudb server")
	flag.StringVar(&cfg.Username, "user", "immudb", "Username for authenticating to immudb")
	flag.StringVar(&cfg.Password, "pass", "immudb", "Password for authenticating to immudb")
	flag.StringVar(&cfg.DBName, "db", "defaultdb", "Name of the database to use")
	flag.IntVar(&cfg.BatchNum, "batchnum", 5, "Number of batches")
	flag.IntVar(&cfg.BatchSize, "batchsize", 1000, "Batch size")

	flag.StringVar(&cfg.ServerSigningPubKey, "server-signing-pubkey", "", "Public key file (ECDSA or ML-DSA) used to verify the server's state signature")
	flag.BoolVar(&cfg.MTLs, "mtls", false, "Connect using mutual TLS")
	flag.StringVar(&cfg.MTLsServername, "mtls-servername", "localhost", "Server name expected in the server certificate")
	flag.StringVar(&cfg.MTLsCert, "mtls-cert", "", "Client certificate file")
	flag.StringVar(&cfg.MTLsPkey, "mtls-pkey", "", "Client private key file")
	flag.StringVar(&cfg.MTLsCA, "mtls-ca", "", "CA certificate file used to verify the server")
	flag.StringVar(&cfg.TLSKeyExchange, "tls-key-exchange", "", "TLS key exchange with -mtls: default or mlkem1024")
}

// Connect opens a session on cfg.DBName; close it with CloseSession.
func Connect(ctx context.Context, cfg *Config) (immuclient.ImmuClient, error) {
	// The client only logs invalid TLS settings, so reject them here.
	if _, err := immuclient.TLSCurvePreferences(cfg.TLSKeyExchange); err != nil {
		return nil, err
	}
	if cfg.TLSKeyExchange != "" && !cfg.MTLs {
		return nil, errors.New("-tls-key-exchange requires -mtls")
	}

	opts := immuclient.DefaultOptions().
		WithAddress(cfg.Addr).
		WithPort(cfg.Port).
		WithServerSigningPubKey(cfg.ServerSigningPubKey)
	if cfg.MTLs {
		opts = opts.WithMTLs(true).
			WithMTLsOptions(immuclient.DefaultMTLsOptions().
				WithServername(cfg.MTLsServername).
				WithCertificate(cfg.MTLsCert).
				WithPkey(cfg.MTLsPkey).
				WithClientCAs(cfg.MTLsCA)).
			WithTLSKeyExchange(cfg.TLSKeyExchange)
	}

	client := immuclient.NewClient().WithOptions(opts)
	if err := client.OpenSession(ctx, []byte(cfg.Username), []byte(cfg.Password), cfg.DBName); err != nil {
		return nil, err
	}
	return client, nil
}

const letterBytes = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ"
const (
	letterIdxBits = 6
	letterIdxMask = 1<<letterIdxBits - 1
	letterIdxMax  = 64 / letterIdxBits
)

// RandBytes returns n random ASCII letters.
func RandBytes(n int) []byte {
	b := make([]byte, n)
	for i, cache, remain := n-1, rand.Uint64(), letterIdxMax; i >= 0; {
		if remain == 0 {
			cache, remain = rand.Uint64(), letterIdxMax
		}
		if idx := int(cache & letterIdxMask); idx < len(letterBytes) {
			b[i] = letterBytes[idx]
			i--
		}
		cache >>= letterIdxBits
		remain--
	}
	return b
}
