# Accessibility test image: Node, Playwright's headless Chromium and axe-core.
# Built in the setup step (needs the internet); the test itself runs offline.
# shortcut: Chromium's system libraries come from Debian's current packages (not
# pinned); pin them if a test run ever changes without a change here.
FROM node:26-bookworm-slim@sha256:4a5807762790d6e489c993634938788d597859e636be4c5219f4f3690119ba2f
ENV PLAYWRIGHT_BROWSERS_PATH=/ms-playwright \
    NPM_CONFIG_UPDATE_NOTIFIER=false
WORKDIR /a11y
COPY package.json package-lock.json ./
RUN npm ci --no-audit --no-fund \
 && npx playwright install --with-deps --only-shell chromium \
 && rm -rf /var/lib/apt/lists/* /root/.npm
COPY check.mjs ./
USER node
CMD ["node", "check.mjs"]
