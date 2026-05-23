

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
