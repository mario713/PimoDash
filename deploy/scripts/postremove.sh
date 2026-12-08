#!/bin/sh
set -e

if [ "$1" = "remove" ]; then
    if [ -d /run/systemd/system ]; then
        systemctl --system daemon-reload >/dev/null || true
    fi
    if [ -x /usr/bin/deb-systemd-helper ]; then
        deb-systemd-helper mask pimodashd.service >/dev/null || true
    fi
fi

if [ "$1" = "purge" ]; then
    if [ -x /usr/bin/deb-systemd-helper ]; then
        deb-systemd-helper purge pimodashd.service >/dev/null || true
        deb-systemd-helper unmask pimodashd.service >/dev/null || true
    fi
    rm -rf /var/lib/pimodash /etc/pimodash
fi
