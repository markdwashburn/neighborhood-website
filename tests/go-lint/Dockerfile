# The Go linter (golangci-lint) together with the libraries the renderer uses, so
# the lint test can run with no network. Built from the app folder (see the go-lint
# service in tests/compose.yaml); used only by the tests.
FROM golangci/golangci-lint:v2.15.0@sha256:fbfcfd12a6f8d7f1b97b3362ca80fc2a244d46863148c73cb88e7793af96c481
WORKDIR /src
# The module cache goes where the unprivileged test user can read it.
ENV GOMODCACHE=/go-mod GOTOOLCHAIN=local GOFLAGS=-mod=readonly
COPY go.mod go.sum ./
RUN go telemetry off \
 && go mod download
# The tests run it as this unprivileged user ("nobody"), with no network.
USER 65534:65534
