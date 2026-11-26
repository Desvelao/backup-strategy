
#!/bin/bash

CONFIG="$(dirname "$(readlink -f "$0")")/external-drive.conf"

if [[ ! -f "$CONFIG" ]]; then
    echo "Missing config: $CONFIG"
    exit 1
fi

source "$CONFIG"

# Discover device by UUID or LABEL
if [[ -n "$UUID" ]]; then
    DEVICE=$(sudo blkid -U "$UUID")
elif [[ -n "$LABEL" ]]; then
    DEVICE=$(sudo blkid -L "$LABEL")
else
    echo "Define UUID or LABEL in config"
    exit 1
fi

case "$1" in
    mount)
        if [[ -z "$DEVICE" ]]; then
            echo "Drive not found"
            exit 1
        fi

        sudo mkdir -p "$MOUNT_POINT"
        sudo mount "$DEVICE" "$MOUNT_POINT" &&
            echo "Mounted $DEVICE at $MOUNT_POINT"
        ;;

    unmount|umount)
        sudo umount "$MOUNT_POINT" &&
            echo "Unmounted $MOUNT_POINT"
        ;;

    *)
        echo "Usage: $0 {mount|unmount}"
        exit 1
        ;;
esac

