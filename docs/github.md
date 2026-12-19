# Set up a GitHub repository

These steps create a public GitHub repository for your copy and turn on the security
settings this project uses. They need the GitHub CLI (`gh`), signed in to your account,
and git access over SSH. Replace `OWNER/REPO` with your account and repository name.

1. Create the repository and set its options:

   ```sh
   R=OWNER/REPO
   gh repo create "$R" --public --disable-wiki --description "A website for our neighborhood"
   gh repo edit "$R" --enable-projects=false --enable-discussions=false \
     --enable-merge-commit=false --enable-rebase-merge=false --enable-squash-merge \
     --delete-branch-on-merge --enable-secret-scanning --enable-secret-scanning-push-protection
   gh api -X PUT "repos/$R/actions/permissions/workflow" \
     -f default_workflow_permissions=read -F can_approve_pull_request_reviews=false
   gh api -X PUT "repos/$R/private-vulnerability-reporting"
   gh api -X PUT "repos/$R/vulnerability-alerts"
   gh api -X PUT "repos/$R/automated-security-fixes"
   gh api -X PUT "repos/$R/immutable-releases"
   printf '%s' '{"enabled":true,"allowed_actions":"selected","sha_pinning_required":true}' |
     gh api -X PUT "repos/$R/actions/permissions" --input -
   printf '%s' '{"github_owned_allowed":true,"verified_allowed":false,"patterns_allowed":[]}' |
     gh api -X PUT "repos/$R/actions/permissions/selected-actions" --input -
   ```

   This turns off unused features (wiki, projects, discussions), merges each pull
   request as one commit, blocks pushes that contain secrets, gives workflows a
   read-only token, turns on private vulnerability reports and Dependabot, makes
   published releases unchangeable (their tags can't be moved or deleted), and lets
   workflows use only GitHub's own actions, each pinned to an exact commit.

2. Push your copy:

   ```sh
   git remote add origin "git@github.com:$R.git"
   git push -u origin main
   ```

3. Protect `main`: no deleting it, no force pushes, only signed commits, changes only
   through pull requests, and the CI checks (`go-tests`, `site-tests`,
   `vulnerabilities`) must pass. Save this as `ruleset.json`:

   ```json
   {
     "name": "Protect main",
     "target": "branch",
     "enforcement": "active",
     "conditions": { "ref_name": { "include": ["~DEFAULT_BRANCH"], "exclude": [] } },
     "rules": [
       { "type": "deletion" },
       { "type": "non_fast_forward" },
       { "type": "required_signatures" },
       { "type": "pull_request", "parameters": {
           "dismiss_stale_reviews_on_push": true,
           "require_code_owner_review": false,
           "require_last_push_approval": false,
           "required_approving_review_count": 0,
           "required_review_thread_resolution": true } },
       { "type": "required_status_checks", "parameters": {
           "strict_required_status_checks_policy": false,
           "required_status_checks": [
             { "context": "go-tests" }, { "context": "site-tests" },
             { "context": "vulnerabilities" } ] } }
     ]
   }
   ```

   Then create the rule:

   ```sh
   gh api -X POST "repos/$R/rulesets" --input ruleset.json
   ```

   Every commit on a pull request's branch must then be signed, or the pull request
   can't be merged. Dependabot's commits and the commits GitHub makes when merging are
   signed already; sign your own by following GitHub's guide,
   https://docs.github.com/en/authentication/managing-commit-signature-verification/about-commit-signature-verification.

4. Turn on code scanning, which checks the code itself (Go, JavaScript and the
   workflow file) for security mistakes, using GitHub's CodeQL:

   ```sh
   gh api -X PATCH "repos/$R/code-scanning/default-setup" \
     -f state=configured -f query_suite=default
   ```

   GitHub then scans every pull request and adds its result to the pull request's
   checks. Nothing is added to the repository. To list what it has found (nothing is
   printed when there are no findings):

   ```sh
   gh api "repos/$R/code-scanning/alerts" --jq '.[] | {rule: .rule.id, state}'
   ```

5. Optional: publish the pages in `docs/` as a website with GitHub Pages:

   ```sh
   gh api -X POST "repos/$R/pages" -f build_type=legacy \
     -f "source[branch]=main" -f "source[path]=/docs"
   ```

   The pages are then public at `https://OWNER.github.io/REPO/`, a minute or two after
   the command, and are published again after each change to `docs/` on `main`. To see
   whether the site is built:

   ```sh
   gh api "repos/$R/pages" --jq '{status, html_url}'
   ```
