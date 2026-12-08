# immudb batch stress

Stress tools for immudb data ingestion, built against the immudb branch
[`feat/pq-combined`](https://github.com/codenotary/immudb/tree/feat/pq-combined),
which adds ML-DSA state signing, ML-KEM TLS key exchange, and a hash algorithm chosen per database.

| Binary | Source | What it does |
|--------|--------|--------------|
| `batch_stress_immudb` | `immudb/cmd/batch_stress` | `SetAll` batches from `-workers` concurrent sessions |
| `batch_stress_asyncgen_immudb` | `immudb/cmd/batch_stress_asyncgen` | Same, with random data pregenerated on every CPU so generation does not throttle inserts |
| `execall_stress_immudb` | `immudb/cmd/execall_stress` | `ExecAll` batches from one session, optionally with verified readback (`-readback`) and periodic index compaction (`-clean`) |

`go doc ./cmd/<name>` (run from `immudb/`) prints each tool's description.

## Building

Requires Go 1.27 (the immudb branch needs it). From the repository root, `make` builds the three static Linux binaries into the root, `make vet` runs `go vet ./...`, and `make clean` removes the binaries.

### Updating to a newer immudb commit

The module pins a single commit of `feat/pq-combined`. `go get` does not accept branch names that contain `/`, so give it the commit hash:

```sh
cd immudb
go get github.com/codenotary/immudb@$(git ls-remote https://github.com/codenotary/immudb.git refs/heads/feat/pq-combined | cut -c1-12)
go mod tidy
```

## How the tools work

- **Data:** every key and every value is 64 random ASCII letters, so keys never repeat and each batch writes `-batchsize` new keys.
- **Transactions:** one batch is one immudb transaction (`SetAll` or `ExecAll`), so `-batchsize` sets the transaction size and `-batchnum` the number of transactions per worker.
- **Sessions:** each worker opens its own session on `-db` with `OpenSession` and closes it when done. There are no token files and no `Login`/`UseDatabase`.
- **Total entries:** `workers × batchnum × batchsize` for the two batch tools, `batchnum × batchsize` for `execall_stress`.

### `execall_stress` options

| Flag | Default | Effect |
|------|---------|--------|
| `-readback` | `false` | Before each batch after the first, `VerifiedGetSince` reads the first key of the previous batch. This checks the inclusion and consistency proofs, plus the state signature when `-server-signing-pubkey` is set. |
| `-clean N` | `-1` (off) | Calls `CompactIndex` every N seconds from a background goroutine. |
| `-mutex` | `false` | Holds a lock around each batch and each compaction, so the two never overlap. |

### Batch tool options

| Flag | Default | Effect |
|------|---------|--------|
| `-workers` | `1` | Number of concurrent sessions inserting in parallel. |

## Common flags

| Flag | Default | Notes |
|------|---------|-------|
| `-addr`, `-port` | `127.0.0.1`, `3322` | immudb gRPC endpoint |
| `-user`, `-pass`, `-db` | `immudb`, `immudb`, `defaultdb` | The database must already exist |
| `-batchnum`, `-batchsize` | `5`, `1000` | Transactions per worker and entries per transaction |
| `-server-signing-pubkey` | | ECDSA or ML-DSA public key (PEM). The client verifies the server's signed state with it during verified reads. |
| `-mtls` | `false` | Connect with mutual TLS |
| `-mtls-servername` | `localhost` | Must match a SAN in the server certificate |
| `-mtls-cert`, `-mtls-pkey` | | Client certificate and private key |
| `-mtls-ca` | | CA that signed the server certificate |
| `-tls-key-exchange` | | `default` or `mlkem1024`. Requires `-mtls`. An invalid value stops the tool before it connects. |

## Reading the output

The tools log through Go's `log` package to stderr:

```
Running on database: defaultdb, using batchnum: 5, batchsize: 1000 and workers: 4.
T1 inserting batch 1 ...
...
T1 DONE: inserted 5000 entries in 116.57ms
```

- Each worker prints its own `DONE` line, and its time covers only that worker's inserts, not connection setup. For overall throughput, divide the total entries by the slowest worker's time.
- `execall_stress` also prints `generation`, `lock`, `vget`, `execall` and `/execall` around every batch. Their timestamps show where each batch spends its time.
- The exit status is 0 on success. If any worker fails, every error is logged and the exit status is 1.

## Full test setup

### Plain server

```sh
immudb --dir ./data --pgsql-server=false --web-server=false --metrics-server=false
./batch_stress_immudb -batchnum 1000 -workers 4
```

### ML-DSA signed state and SHA-512

The server only accepts a *seed-only* PKCS#8 ML-DSA key. OpenSSL 3.5 or later writes one this way:

```sh
openssl genpkey -algorithm ML-DSA-65 | openssl pkey -provparam ml-dsa.output_formats=seed-only -out mldsa.key
openssl pkey -in mldsa.key -pubout -out mldsa.pub

immudb --dir ./data --signingKey mldsa.key --hash-algorithm sha512
./execall_stress_immudb -batchnum 100 -readback -server-signing-pubkey mldsa.pub
```

`--hash-algorithm` only applies to databases created after it is set, including `defaultdb` on first start, so use a fresh `--dir`. Passing the wrong public key makes `-readback` fail with `mldsa: invalid signature`, which is a quick way to confirm that verification is on.

### mTLS with ML-KEM-1024

Throwaway CA, server and client certificates:

```sh
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes \
  -keyout ca.key -out ca.pem -days 7 -subj /CN=stress-ca
for n in server client; do
  openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes \
    -keyout $n.key -out $n.csr -subj /CN=localhost
  openssl x509 -req -in $n.csr -CA ca.pem -CAkey ca.key -CAcreateserial -out $n.pem -days 7 \
    -extfile <(printf "subjectAltName=DNS:localhost,IP:127.0.0.1\nextendedKeyUsage=serverAuth,clientAuth")
done
```

```sh
immudb --dir ./data --mtls --certificate server.pem --pkey server.key --clientcas ca.pem \
  --tls-key-exchange mlkem1024

./batch_stress_immudb -mtls -mtls-cert client.pem -mtls-pkey client.key -mtls-ca ca.pem \
  -tls-key-exchange mlkem1024 -batchnum 100 -workers 4
```

A server started with `--tls-key-exchange mlkem1024` accepts only ML-KEM-1024. The same command without `-tls-key-exchange mlkem1024` fails with `tls: handshake failure`, which shows the post-quantum key exchange is enforced.

## Troubleshooting

| Symptom | Cause and fix |
|---------|---------------|
| `failed to validate the identity of the server` | The client caches the server's identity and last verified state in `.identity-*` and `.state-*` files in the **current directory**. If you recreate the server (new `--dir`) on the same address and port, delete those files or run the tool from a different directory. |
| `CompactIndex error: ... compaction threshold not yet reached` | The server skipped compaction because the index has not changed enough since the last one. This is expected with a short `-clean` interval and does not stop the run. |
| `ML-DSA private keys with both seed and expanded key are not supported` (server log) | Convert the key to seed-only as shown above. |
| `-tls-key-exchange requires -mtls` | The key exchange only applies to TLS connections; add the `-mtls*` flags. |
| `tls: handshake failure` | The client and server key exchanges don't match, or a certificate isn't trusted. Check `-mtls-ca`, `-mtls-servername` and `-tls-key-exchange`. |

## Changes from the immudb 0.9 version

- The token API (`NewImmuClient`, `Login`, `UseDatabase`, the `authorization` metadata header, `Logout`, `WithTokenFileName`) is replaced by `NewClient` + `OpenSession` / `CloseSession`.
- `github.com/golang/protobuf/ptypes/empty` → `google.golang.org/protobuf/types/known/emptypb`. `rand.Seed` → `math/rand/v2`.
- The three tools are now one Go module with shared code in `immudb/internal/stress`.
- The flags for signing keys, mTLS and the TLS key exchange are new. `-addr` now defaults to `127.0.0.1`.
- `execall_stress` no longer crashes on a failed `ExecAll`. Workers that fail now close their session before the tool exits.
- The Codenotary Cloud (`cnlc`) and immudb 0.8 variants are gone.
