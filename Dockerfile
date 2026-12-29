FROM golang:1.23-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /laundry-kiloan .

FROM alpine:3.20

RUN apk add --no-cache ca-certificates
WORKDIR /app
COPY --from=build /laundry-kiloan /app/laundry-kiloan

ENV SERVER_ADDRESS=0.0.0.0:8080
ENV DATABASE_PATH=/data/laundry.db
RUN mkdir -p /data

EXPOSE 8080
CMD ["/app/laundry-kiloan"]
