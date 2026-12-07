setup:
	# https://taskfile.dev/docs/installation#install-script
	sh -c "$$(curl --location https://taskfile.dev/install.sh)" -- -d
	# https://golangci-lint.run/docs/welcome/install/local/
	curl -sSfL https://golangci-lint.run/install.sh | sh -s -- -b $$(go env GOPATH)/bin
