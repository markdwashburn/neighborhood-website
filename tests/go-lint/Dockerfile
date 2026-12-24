# The Go linter (golangci-lint) together with the libraries the app uses, so
# the lint test can run with no network. Built from the app folder (see the go-lint
# service in tests/compose.yaml); used only by the tests.
FROM golangci/golangci-lint:v2.16.0@sha256:8e228091f8898f4c47250baee41ec2a45efe3a4e8d34872a3d041b05ce86ff93
WORKDIR /src
# The module cache goes where the unprivileged test user can read it.
ENV GOMODCACHE=/go-mod GOTOOLCHAIN=local GOFLAGS=-mod=readonly
COPY go.mod go.sum ./
RUN go telemetry off \
 && go mod download
# The tests run it as this unprivileged user ("nobody"), with no network.
USER 65534:65534
