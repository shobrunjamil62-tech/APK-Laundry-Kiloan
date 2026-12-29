#!/bin/bash
set -e

sudo apt-get update
sudo apt-get install -y ca-certificates curl git

if ! command -v docker >/dev/null 2>&1; then
  curl -fsSL https://get.docker.com | sudo sh
  sudo systemctl enable --now docker
  sudo usermod -aG docker "$USER"
fi

sudo ufw allow 22/tcp
sudo ufw allow 8080/tcp

docker compose up -d --build

echo "Aplikasi sedang dijalankan pada port 8080."
