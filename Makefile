APP := android-tool
BIN := bin/$(APP)

.PHONY: build run clean cross

build:
	go build -trimpath -ldflags "-s -w" -o $(BIN) .

run: build
	./$(BIN)

clean:
	rm -rf bin

# 交叉编译常见平台（前端已内嵌，产物单文件即可运行）
cross:
	GOOS=darwin  GOARCH=arm64 go build -trimpath -ldflags "-s -w" -o bin/$(APP)-darwin-arm64 .
	GOOS=darwin  GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o bin/$(APP)-darwin-amd64 .
	GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o bin/$(APP)-windows-amd64.exe .
	GOOS=linux   GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o bin/$(APP)-linux-amd64 .
