# The signed Fahis keyboard

`fahis-ime.apk` in this folder is embedded in every Fahis binary. It is built from `android/unicode-ime` and signed
with the release key. Do not copy a debug build here in a commit. A build without it still works, but Fahis then
has no Android keyboard unless one is placed at `$FAHIS_HOME/cache/ime/fahis-ime.apk`.
