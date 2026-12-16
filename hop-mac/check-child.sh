#!/bin/sh
# A stand-in for "hop app", for "Hop --check hop-mac/check-child.sh": a door, a line split
# across two writes, junk, a count, a log line, and then it ends by itself so the shell starts it again.
echo '{"event":"door","url":"http://127.0.0.1:45555/open?k=x"}'
printf '{"event":"state",'; sleep 0.2; echo '"state":"running"}'
echo 'junk'
echo '{"event":"waiting","count":2}'
echo "stand-in log line" >&2
sleep 1
exit 1
