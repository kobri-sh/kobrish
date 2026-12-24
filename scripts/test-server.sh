#!/usr/bin/env bash
# A Debian server in a Docker container for TestRealServer: OpenSSH, systemd,
# sudo, nginx, cron and a service that always fails. It listens on this computer
# only. The container may change its own cgroups, as systemd needs; nothing of
# this computer is mounted into it.
#
#   scripts/test-server.sh          # build and start, prints how to run the test
#   scripts/test-server.sh stop     # remove the container and its image
set -euo pipefail

NAME=kobrish-test-server
PORT="${PORT:-2299}"

if [ "${1:-}" = stop ]; then
  docker rm -f "$NAME"
  docker rmi "$NAME"
  exit
fi

docker build -q -t "$NAME" - <<'EOF'
FROM debian:12-slim
RUN apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends \
    systemd systemd-sysv dbus openssh-server sudo nginx-light cron bash-completion vim-tiny less procps \
    python3-minimal tmux htop >/dev/null && apt-get clean && rm -rf /var/lib/apt/lists/*
RUN useradd -m -s /bin/bash -G sudo tester && echo 'tester:secret pw1' | chpasswd && ssh-keygen -A && \
    mkdir -p /var/www/site && chown tester /var/www/site
RUN printf '[Unit]\nDescription=Always broken\n[Service]\nExecStart=/bin/false\n[Install]\nWantedBy=multi-user.target\n' \
    > /etc/systemd/system/broken.service && systemctl enable broken nginx ssh cron
CMD ["/lib/systemd/systemd"]
EOF

docker rm -f "$NAME" >/dev/null 2>&1 || true
docker run -d -t --name "$NAME" --hostname web1 --cgroupns=private --cap-add SYS_ADMIN \
  --security-opt seccomp=unconfined --security-opt apparmor=unconfined --security-opt writable-cgroups=true \
  -e container=docker --stop-signal SIGRTMIN+3 --tmpfs /run --tmpfs /run/lock --tmpfs /tmp \
  -p "127.0.0.1:$PORT:22" "$NAME" >/dev/null

echo "tester@127.0.0.1:$PORT, password: secret pw1"
echo "REAL_SERVER=127.0.0.1:$PORT go test ./pkg/ui -run TestRealServer -count=1 -v"
