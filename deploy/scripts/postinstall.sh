#!/bin/sh
set -e

case "$1" in
configure | abort-upgrade | abort-remove | abort-deconfigure) ;;
*) exit 0 ;;
esac

if ! getent passwd pimodash >/dev/null; then
    adduser --system --group --no-create-home --home /var/lib/pimodash pimodash
fi

for group in spi i2c gpio; do
    if getent group "$group" >/dev/null; then
        adduser pimodash "$group"
    fi
done

if [ ! -s /etc/pimodash/token ]; then
    (umask 077 && od -An -N32 -tx1 /dev/urandom | tr -d ' \n' >/etc/pimodash/token)
fi
chown root:pimodash /etc/pimodash/token
chmod 0640 /etc/pimodash/token

if command -v raspi-config >/dev/null; then
    raspi-config nonint do_spi 0
    raspi-config nonint do_i2c 0
else
    echo "pimodashd: raspi-config was not found; enable SPI and I2C yourself."
fi

reboot_needed=no
boot_config=/boot/firmware/config.txt
if [ ! -f "$boot_config" ]; then
    echo "pimodashd: $boot_config was not found; add dtoverlay=spi0-0cs to your boot configuration yourself."
elif ! grep -q '^dtoverlay=spi0-0cs' "$boot_config"; then
    printf '\n[all]\ndtoverlay=spi0-0cs\n' >>"$boot_config"
    reboot_needed=yes
fi

deb-systemd-helper unmask pimodashd.service >/dev/null || true
if deb-systemd-helper --quiet was-enabled pimodashd.service; then
    deb-systemd-helper enable pimodashd.service >/dev/null || true
else
    deb-systemd-helper update-state pimodashd.service >/dev/null || true
fi

if [ -d /run/systemd/system ]; then
    systemctl --system daemon-reload >/dev/null || true
fi

if [ "$reboot_needed" = yes ]; then
    echo "pimodashd: reboot to activate the spi0-0cs overlay; the service starts on boot."
elif [ -d /run/systemd/system ]; then
    deb-systemd-invoke restart pimodashd.service >/dev/null || echo "pimodashd: the service did not start; see: journalctl -u pimodashd"
fi

if [ -z "$2" ]; then
    echo "pimodashd: clients authenticate with the bearer token in /etc/pimodash/token."
fi
