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

// Batch_stress_asyncgen is batch_stress with random data pregenerated in the
// background.
//
// One generator per CPU fills a buffered channel with every key and value the
// run needs, so workers spend their time on SetAll rather than on generation.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"runtime"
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

	rnd := startRnd(64, 2*cfg.BatchNum*cfg.BatchSize*(*workers))

	var wg sync.WaitGroup
	errs := make(chan error, *workers)
	for i := range *workers {
		wg.Go(func() {
			if err := work(&cfg, i+1, rnd); err != nil {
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

func work(cfg *stress.Config, tnum int, rnd <-chan []byte) error {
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
				Key:   <-rnd,
				Value: <-rnd,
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

// startRnd pregenerates vals random values of the given size on every CPU, so generation does not stall inserts.
func startRnd(size, vals int) <-chan []byte {
	rnd := make(chan []byte, 65536)
	cpu := runtime.NumCPU()
	for c := range cpu {
		go func() {
			for i := c; i < vals; i += cpu {
				rnd <- stress.RandBytes(size)
			}
		}()
	}
	return rnd
}
