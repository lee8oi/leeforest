.PHONY: build clean test run

APP_NAME := leeforest
BUILD_DIR := bin

build:
	mkdir -p $(BUILD_DIR)
	GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o $(BUILD_DIR)/$(APP_NAME) ./cmd/gateway

test:
	go test ./...

run: build
	./$(BUILD_DIR)/$(APP_NAME) -config config.json

clean:
	rm -rf $(BUILD_DIR)

# NOTE: Deployment is git push-to-deploy only:
#   git push vps main     (deploy to VPS)
#   git push origin main  (update GitHub mirror)
# The old scp/rsync-based deploy targets were removed in favor of the
# single git-based deployment flow (see docs/gateway-operations.md).
