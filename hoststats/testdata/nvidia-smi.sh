#!/bin/sh
# Stands for nvidia-smi on a host with one GPU. A query that repeats stays up until it is ended.
for arg in "$@"; do
	case $arg in
	-lms | pmon) exec sleep 60 ;;
	esac
done
echo "0, 8192, 25, 1024, 40, 30"
