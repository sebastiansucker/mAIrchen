# Multi-stage build für Go Backend
FROM golang:1.27-alpine AS builder

WORKDIR /app

# Copy go mod files
COPY backend/go.mod backend/go.sum* ./

# Download dependencies
RUN go mod download

# Copy source code
COPY backend/ ./

# Build the application
RUN CGO_ENABLED=0 GOOS=linux go build -a -installsuffix cgo -o main .

# Final stage with Nginx
FROM nginx:alpine

# Install ca-certificates for API calls, and tini as PID 1 so signals reach
# start-go.sh's children correctly and zombie processes get reaped
RUN apk --no-cache add ca-certificates tini

# Copy Go binary (gws.md is now embedded in the binary)
COPY --from=builder /app/main /app/main

# Copy frontend files
COPY frontend/ /usr/share/nginx/html/

# Copy nginx configuration
COPY docker/nginx-combined.conf /etc/nginx/conf.d/default.conf
COPY docker/security-headers.conf /etc/nginx/security-headers.conf

# Nginx logs ~100 notice lines on every start and stop (one per worker); keep warnings and errors
RUN sed -i 's|^\(error_log .*\) notice;|\1 warn;|' /etc/nginx/nginx.conf && grep -q '^error_log .* warn;' /etc/nginx/nginx.conf

# Copy startup script
COPY docker/start-go.sh /start.sh
RUN chmod +x /start.sh

EXPOSE 80

# Override the SIGQUIT stop signal inherited from the nginx base image:
# start-go.sh only traps SIGTERM/SIGINT, so `docker stop` must send SIGTERM.
STOPSIGNAL SIGTERM

ENTRYPOINT ["/sbin/tini", "--"]
CMD ["/start.sh"]
