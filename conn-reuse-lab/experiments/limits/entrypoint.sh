#!/bin/sh
# usage: entrypoint.sh <delay each way, in ms> <worker binary> [worker flags]
set -e
# Loopback packets are normally 64 KB, so a new connection could deliver far
# more in its first round trip than on a real network. Make them normal size.
ip link set lo mtu 1500
ethtool -K lo tso off gso off gro off
tc qdisc add dev lo root netem delay "$1ms" limit 100000
shift
exec "$@"
