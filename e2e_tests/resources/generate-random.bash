#!/bin/bash

blocksize=$1
totalblocks=$2
skipfactor=$3

for ((i=1; i<=totalblocks; i++)); do
  if ((i % skipfactor == 0)); then
    dd if=/dev/urandom bs=$blocksize count=1 2>/dev/null
  else
    dd if=/dev/zero bs=$blocksize count=1 2>/dev/null
  fi
done
