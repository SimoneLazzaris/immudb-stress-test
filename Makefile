BINARIES := batch_stress_immudb batch_stress_asyncgen_immudb execall_stress_immudb

.PHONY: all
all: $(BINARIES)

.PHONY: $(BINARIES)
batch_stress_immudb:
	cd immudb && CGO_ENABLED=0 GOOS=linux go build -o ../$@ ./cmd/batch_stress

batch_stress_asyncgen_immudb:
	cd immudb && CGO_ENABLED=0 GOOS=linux go build -o ../$@ ./cmd/batch_stress_asyncgen

execall_stress_immudb:
	cd immudb && CGO_ENABLED=0 GOOS=linux go build -o ../$@ ./cmd/execall_stress

.PHONY: vet
vet:
	cd immudb && go vet ./...

.PHONY: clean
clean:
	$(RM) $(BINARIES)
