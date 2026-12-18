# Builds the renderer: a program that runs once, builds the finished site from the
# content in its database, and exits. Stage 1 compiles it; stage 2 holds only the
# compiled program.

# Stage 1: compile. This image (Go and Debian) is used only here and never shipped.
FROM golang:1.27.5-trixie@sha256:0927a69e8e51ee2a7c8a9eebd81faf0dc9b363f3192a7e84f8c9b41635565f3c AS build
WORKDIR /src
# Download the libraries the program uses (the SQLite database engine and what it
# needs). go.mod names each one's exact version and go.sum its checksum: Go refuses
# a download that doesn't match. This is the only step that uses the network.
COPY go.mod go.sum ./
RUN go telemetry off \
 && GOTOOLCHAIN=local go mod download
COPY . .
# --network=none: the build itself can't download anything; GOFLAGS=-mod=readonly
# makes it fail if go.mod or go.sum is out of date. CGO_ENABLED=0 makes a
# self-contained program; -trimpath keeps this machine's folder names out of it;
# GOTOOLCHAIN=local stops Go fetching another version of itself. "go telemetry off"
# keeps Go from recording usage data.
RUN --network=none go telemetry off \
 && CGO_ENABLED=0 GOTOOLCHAIN=local GOFLAGS=-mod=readonly go build -trimpath -o /render . \
 && mkdir /out \
 && mkdir -m 700 /data

# Stage 2: distroless "static" has no shell or package manager, only what a
# self-contained program needs; :nonroot runs as user 65532.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=build /render /render
# The output folder, owned by the renderer's user. Docker copies it, with its owner,
# into the empty "public" volume the first time the volume is used.
COPY --from=build --chown=65532:65532 /out /out
# The data folder (the database and images), the same way, into the "data" volume.
# Mode 700: only the renderer's user can read it.
COPY --from=build --chown=65532:65532 /data /data
USER 65532:65532
# With no command it builds the site, from /content, /data and /out. Other commands
# (check, import, export, backup, restore) are given after the service name.
ENTRYPOINT ["/render"]
