COMPOSE = docker compose

.PHONY: up demo down check

up:
	$(COMPOSE) -p qor-testnet -f compose.yaml -f compose.testnet.yaml up -d --build --wait

demo:
	$(COMPOSE) -p qor-demo -f compose.yaml up -d --build --wait

down:
	$(COMPOSE) -p qor-testnet -f compose.yaml -f compose.testnet.yaml down
	$(COMPOSE) -p qor-demo -f compose.yaml down

check:
	cd backend && go test ./...
	cd web && npm run lint && npm test && npm run build
	cd signer-wasm && npm test
	cargo test --locked -p zcash-svc -p qor-signer-wasm
