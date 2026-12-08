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

// Batch_stress ingests random key-value pairs into immudb with SetAll.
//
// Each of -workers goroutines opens its own session and submits -batchnum
// batches of -batchsize 64-byte keys and values, one transaction per batch.
// Keys and values are generated inline, so on fast servers generation time is
// part of the measurement; batch_stress_asyncgen removes it.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	"github.com/codenotary/immudb/pkg/api/schema"

	"github.com/vchain-us/immudb_batch_stress/immudb/internal/stress"
)

func main() {
	var cfg stress.Config
	stress.RegisterFlags(&cfg)
	workers := flag.Int("workers", 1, "Concurrent insertions")
	flag.Parse()

	log.Printf("Running on database: %s, using batchnum: %d, batchsize: %d and workers: %d.\n",
		cfg.DBName, cfg.BatchNum, cfg.BatchSize, *workers)

	var wg sync.WaitGroup
	errs := make(chan error, *workers)
	for i := range *workers {
		wg.Go(func() {
			if err := work(&cfg, i+1); err != nil {
				errs <- err
			}
		})
	}
	wg.Wait()
	close(errs)

	failed := false
	for err := range errs {
		log.Println(err)
		failed = true
	}
	if failed {
		os.Exit(1)
	}
}

func work(cfg *stress.Config, tnum int) error {
	ctx := context.Background()

	client, err := stress.Connect(ctx, cfg)
	if err != nil {
		return fmt.Errorf("T%d failed to open session: %w", tnum, err)
	}
	defer client.CloseSession(ctx)

	var counter uint64
	starttime := time.Now()

	for i := range cfg.BatchNum {
		log.Printf("T%d inserting batch %d ...", tnum, i+1)

		kvs := make([]*schema.KeyValue, cfg.BatchSize)
		for j := range kvs {
			kvs[j] = &schema.KeyValue{
				Key:   stress.RandBytes(64),
				Value: stress.RandBytes(64),
			}
		}

		if _, err := client.SetAll(ctx, &schema.SetRequest{KVs: kvs}); err != nil {
			return fmt.Errorf("T%d failed to submit batch %d: %w", tnum, i+1, err)
		}
		counter += uint64(cfg.BatchSize)
	}
	log.Printf("T%d DONE: inserted %d entries in %s", tnum, counter, time.Since(starttime))
	return nil
}
