.PHONY: build build-go test setup serve doctor clean

build:
	cd web && bun install --frozen-lockfile && bun run build
	go build -o ao ./cmd/ao

build-go:
	go build -o ao ./cmd/ao

test:
	go test ./...

setup:
	./ao setup --yes --port 3095

serve:
	./ao serve --port 3095

doctor:
	./ao doctor

clean:
	rm -f ao
