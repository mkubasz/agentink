#!/bin/sh
# The hours of a day, or a failure when the door does not say them.
grep "^$1:" "$(dirname "$0")/hours.txt" && exit 0
echo "$1: the door says nothing"
exit 1
