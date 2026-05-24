

.PHONY: dev run templ server css build-templ build-css install-templ install-pnpm

dev:
	make -j3 templ server css

run:
	go run ./cmd/main.go

templ:
	templ generate --watch --proxy="http://localhost:3000"

server:
	air

css:
	npx @tailwindcss/cli -i ./static/input.css -o ./assets/styles.css --watch

build-templ: 
	templ generate

build-css:
	npx @tailwindcss/cli -i ./static/input.css -o ./assets/styles.css

# Installs the templ CLI (required for `templ generate`).
install-templ:
	go install github.com/a-h/templ/cmd/templ@latest

# Installs pnpm (used for frontend deps and Tailwind CLI).
install-pnpm:
	corepack enable
	corepack prepare pnpm@latest --activate

build-server:
	go build -o server ./cmd/main.go

build: build-templ build-css build-server
