# Runs in the rungvx sandbox from /src, where zeroperl-update unpacks the
# zeroperl source, the docker stand-in and this script. Build logs go to
# stderr; stdout carries only the build output as a tar stream.
set -e
exec 3>&1 1>&2
install -m 0755 /src/docker /usr/local/bin/docker
cd /src/zeroperl
./build.sh run full
cd output
tar -cf - zeroperl.wasm LICENSE THIRD_PARTY_NOTICES.md "perl-wasi-prefix/lib/$PERL_VERSION" >&3
