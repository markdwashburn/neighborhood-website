// Checks every HTML page of the built site (mounted at /site) for accessibility
// problems with axe-core (WCAG 2.0, 2.1 and 2.2, levels A and AA), in light and dark
// mode. With EDITOR_URL set, it also checks the editor's pages that need no sign-in.
// Exits 1 if any page has a problem.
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

// /site/index.html is served as /, /site/about.html as /about.html. The pages in
// editor-error/ belong to the editor: only its address serves them.
const files = readdirSync("/site", { recursive: true }).filter((file) => file.endsWith(".html"));
const isEditorPage = (file) => file.startsWith("editor-error/");
const pages = files
  .filter((file) => !isEditorPage(file))
  .map((file) => "/" + file.replace(/(^|\/)index\.html$/, "$1"))
  .map((path) => ({ name: path, url: base + path }));

// The editor is reached by its name (the web server picks it by name, so an IP
// address won't do): the sign-in page, and the message page a bad link gets. Each
// must answer with the status given, so that a refusal page isn't checked by mistake.
const editor = process.env.EDITOR_URL;
if (editor) {
  pages.push(
    { name: "editor /sign-in", url: editor + "/sign-in", status: 200 },
    { name: "editor message page", url: editor + "/enroll/not-a-real-link", status: 404 },
    ...files.filter(isEditorPage).map((file) => ({ name: "editor /" + file, url: `${editor}/${file}`, status: 200 })),
  );
}

// Loads a page. The web server limits how often one address may ask for the
// editor's sign-in pages (status 429); wait and try again when that happens.
async function load(page, { name, url, status }) {
  for (let tries = 0; ; tries++) {
    const response = await page.goto(url);
    if (!status || response.status() === status) return;
    if (response.status() !== 429 || tries === 10) {
      throw new Error(`${name}: status ${response.status()}, want ${status}`);
    }
    await new Promise((r) => setTimeout(r, 6500));
  }
}

// Wait for the site to start (up to 5 seconds).
for (let tries = 0; ; tries++) {
  try { await fetch(base); break; }
  catch (error) { if (tries === 10) throw error; await new Promise((r) => setTimeout(r, 500)); }
}

// HttpsUpgrades off: Chrome would otherwise try the editor's name over HTTPS first,
// which the test site doesn't serve.
const browser = await chromium.launch({ args: ["--disable-features=HttpsUpgrades"] });
let problems = 0;
for (const target of pages) {
  const path = target.name;
  for (const colorScheme of ["light", "dark"]) {
    const context = await browser.newContext({ colorScheme });
    const page = await context.newPage();
    await load(page, target);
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
  : `${pages.length} page(s) passed in light and dark mode`);
process.exit(problems ? 1 : 0);
