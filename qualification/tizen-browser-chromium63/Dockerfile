# Chromium 63 (snapshot r508578, Linux_x64) for Fahis's Tizen browser qualification. A 2017 browser with known holes:
# run it only from chrome63-wrapper.sh (a Docker --internal network, no route out). Build context: this file plus the
# unzipped chrome-linux/ folder of the snapshot (see ../tizen-browser-chromium63.md). bullseye's security suite has moved
# to the archive, so its line is dropped; bookworm has no libgconf-2-4, which this build needs.
FROM --platform=linux/amd64 debian:bullseye-slim
RUN sed -i "/security/d" /etc/apt/sources.list && apt-get update && apt-get install -y --no-install-recommends \
    libnss3 libgconf-2-4 socat libxss1 libasound2 libatk1.0-0 libatk-bridge2.0-0 libgtk-3-0 libx11-xcb1 libxtst6 \
    libxcomposite1 libxcursor1 libxdamage1 libxi6 libxrandr2 libcups2 libdbus-1-3 libexpat1 libfontconfig1 \
    libpango-1.0-0 libpangocairo-1.0-0 fonts-dejavu-core fonts-noto-core ca-certificates \
 && rm -rf /var/lib/apt/lists/*
COPY --chmod=755 chrome-linux /opt/chrome-linux
RUN useradd -m c63
USER c63
ENTRYPOINT ["/opt/chrome-linux/chrome"]
