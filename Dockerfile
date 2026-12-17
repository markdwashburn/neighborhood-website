# Serve the static files in site/ with nginx.
# Only this file and nginx/ know about nginx; site/ stays server-independent.
# Pinned to an exact image (digest); the tag shows which release line updates follow.
FROM nginx/nginx-unprivileged:stable-alpine-slim@sha256:2f4941bde3c236817a85477f838e0a327cca4f221a20d01bcd49d5b34153636f
# Run as the base image's unprivileged nginx user (UID 101), never as root.
USER 101
COPY nginx/default.conf /etc/nginx/conf.d/default.conf
COPY site/ /usr/share/nginx/html/
