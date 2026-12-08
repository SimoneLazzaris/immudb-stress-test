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

// Execall_stress ingests random key-value pairs into immudb with ExecAll,
// optionally interleaved with verified reads and index compaction.
//
// It uses a single session. With -readback, before each batch it reads the
// first key of the previous batch with VerifiedGetSince, which checks the
// inclusion proof and, with -server-signing-pubkey, the server's state
// signature. With -clean N it calls CompactIndex every N seconds; -mutex keeps
// compaction and inserts from overlapping.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/codenotary/immudb/pkg/api/schema"
	immuclient "github.com/codenotary/immudb/pkg/client"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/vchain-us/immudb_batch_stress/immudb/internal/stress"
)

var (
	cfg           stress.Config
	cleanInterval int
	useMutex      bool
	readBack      bool
)

func cleaner(ctx context.Context, client immuclient.ImmuClient, end <-chan struct{}, mu *sync.Mutex) {
	ticker := time.NewTicker(time.Duration(cleanInterval) * time.Second)
	defer ticker.Stop()
	for i := 0; ; i++ {
		select {
		case <-ticker.C:
			if useMutex {
				mu.Lock()
			}
			log.Printf("Starting cleanup %d", i)
			starttime := time.Now()
			if err := client.CompactIndex(ctx, &emptypb.Empty{}); err != nil {
				log.Printf("CompactIndex error: %s", err)
			}
			if useMutex {
				mu.Unlock()
			}
			log.Printf("Ended cleanup in %s", time.Since(starttime))
		case <-end:
			return
		}
	}
}

func main() {
	stress.RegisterFlags(&cfg)
	flag.IntVar(&cleanInterval, "clean", -1, "Time between index compactions (in seconds)")
	flag.BoolVar(&useMutex, "mutex", false, "Use mutex between inserts and compaction")
	flag.BoolVar(&readBack, "readback", false, "Use VerifiedGetSince after a batch")
	flag.Parse()

	log.Printf("Running on database: %s, using batchnum: %d and batchsize: %d.\n",
		cfg.DBName, cfg.BatchNum, cfg.BatchSize)

	ctx := context.Background()

	client, err := stress.Connect(ctx, &cfg)
	if err != nil {
		log.Fatalln("Failed to open session. Reason:", err)
	}

	if err := run(ctx, client); err != nil {
		_ = client.CloseSession(ctx)
		log.Fatalln(err)
	}
	_ = client.CloseSession(ctx)
}

func run(ctx context.Context, client immuclient.ImmuClient) error {
	var counter uint64
	starttime := time.Now()
	end := make(chan struct{})
	mu := &sync.Mutex{}
	if cleanInterval > 0 {
		go cleaner(ctx, client, end, mu)
		defer close(end)
	}

	var aKey []byte
	var aTx uint64
	for i := range cfg.BatchNum {
		log.Println("inserting batch", i+1, "...")

		ops := make([]*schema.Op, cfg.BatchSize)
		log.Printf("generation")
		for j := range ops {
			ops[j] = &schema.Op{
				Operation: &schema.Op_Kv{
					Kv: &schema.KeyValue{
						Key:   stress.RandBytes(64),
						Value: stress.RandBytes(64),
					},
				},
			}
		}

		if useMutex {
			log.Printf("lock")
			mu.Lock()
		}
		if aKey != nil && readBack {
			log.Printf("vget")
			if _, err := client.VerifiedGetSince(ctx, aKey, aTx); err != nil {
				if useMutex {
					mu.Unlock()
				}
				return fmt.Errorf("failed to readback: %w", err)
			}
		}
		log.Printf("execall")
		hdr, err := client.ExecAll(ctx, &schema.ExecAllRequest{Operations: ops})
		log.Printf("/execall")
		if useMutex {
			mu.Unlock()
			log.Printf("unlock")
		}
		if err != nil {
			return fmt.Errorf("failed to submit batch %d: %w", i+1, err)
		}
		counter += uint64(cfg.BatchSize)

		aTx = hdr.Id
		aKey = ops[0].GetKv().GetKey()
	}
	log.Println("DONE: inserted", counter, "entries in", time.Since(starttime))
	return nil
}
