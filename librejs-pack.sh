#!/bin/sh
# Forgejo -- Self-hosted lightweight software forge
# Copyright © 2026 Adam Faiz <adam.faiz@disroot.org>
#
# Copying and distribution of this file, with or without modification,
# are permitted in any medium without royalty provided the copyright
# notice and this notice are preserved.  This file is offered as-is,
# without any warranty.
#
# Commentary: Produces source archives suitable for a web labels page.

output=$1
shift
files=$@

if [ "$output" = "--help" ]; then
    echo "Usage: librejs-pack.sh OUTPUT_TARBALL [FILE]..."
    exit 0
fi

if [ -e 00-INDEX ]; then rm 00-INDEX; fi
for f in $files; do
    if [ "`file -b --extension $f`" = "js" -o "${f##*.}" = "js" ]; then
       printf "%s\n" $f >> 00-INDEX;
    fi
done

if [ ! -e 00-INDEX ]; then
    printf "INFO: archive '%s' has no JavaScript files\n" $output
    touch 00-INDEX
fi

tar -czf $output 00-INDEX $files
