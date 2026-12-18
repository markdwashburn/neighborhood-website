// Checks every HTML page of the rendered site (mounted at /site) for accessibility
// problems with axe-core (WCAG 2.0, 2.1 and 2.2, levels A and AA), in light and dark
// mode. Exits 1 if any page has a problem.
import { readdirSync } from "node:fs";
import { lookup } from "node:dns/promises";
import { chromium } from "playwright";
import AxeBuilder from "@axe-core/playwright";

// Load pages by IP address: Chrome switches the test site's host name ("web") to
// HTTPS, which the test site doesn't serve, but leaves IP addresses on plain HTTP.
const url = new URL(process.env.BASE_URL);
url.hostname = (await lookup(url.hostname)).address;
const base = url.origin;
const tags = ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"];

// /site/index.html is served as /, /site/about.html as /about.html.
const paths = readdirSync("/site", { recursive: true })
  .filter((file) => file.endsWith(".html"))
  .map((file) => "/" + file.replace(/(^|\/)index\.html$/, "$1"));

// Wait for the site to start (up to 5 seconds).
for (let tries = 0; ; tries++) {
  try { await fetch(base); break; }
  catch (error) { if (tries === 10) throw error; await new Promise((r) => setTimeout(r, 500)); }
}

const browser = await chromium.launch();
let problems = 0;
for (const path of paths) {
  for (const colorScheme of ["light", "dark"]) {
    const context = await browser.newContext({ colorScheme });
    const page = await context.newPage();
    await page.goto(base + path);
    const { violations } = await new AxeBuilder({ page }).withTags(tags).analyze();
    for (const violation of violations) {
      problems += violation.nodes.length;
      console.log(`${path} (${colorScheme}) ${violation.id}: ${violation.help}`);
      for (const node of violation.nodes) console.log(`  at ${node.target.join(" ")}`);
    }
    await context.close();
  }
}
await browser.close();
console.log(problems
  ? `${problems} accessibility problem(s) found`
  : `${paths.length} page(s) passed in light and dark mode`);
process.exit(problems ? 1 : 0);
