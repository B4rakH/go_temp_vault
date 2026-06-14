FROM golang:1.25-alpine AS builder

WORKDIR /app

COPY go.mod go.sum ./
RUN go mod download

COPY . .

RUN CGO_ENABLED=0 go build -o /vault ./server

# ---

FROM alpine:3.22

WORKDIR /app

COPY --from=builder /vault .

RUN mkdir -p /app/storage

EXPOSE 8080

CMD ["./vault"]
