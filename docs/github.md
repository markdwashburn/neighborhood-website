# Set up a GitHub repository

These steps create a public GitHub repository for your copy and turn on the security
settings this project uses. They need the GitHub CLI (`gh`), logged in to your account,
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
   ```

   This turns off unused features (wiki, projects, discussions), merges each pull
   request as one commit, blocks pushes that contain secrets, gives workflows a
   read-only token, turns on private vulnerability reports and Dependabot, and makes
   published releases unchangeable (their tags can't be moved or deleted).

2. Push your copy:

   ```sh
   git remote add origin "git@github.com:$R.git"
   git push -u origin main
   ```

3. Protect `main`: no deleting it, no force pushes, and changes only through pull
   requests. Save this as `ruleset.json`:

   ```json
   {
     "name": "Protect main",
     "target": "branch",
     "enforcement": "active",
     "conditions": { "ref_name": { "include": ["~DEFAULT_BRANCH"], "exclude": [] } },
     "rules": [
       { "type": "deletion" },
       { "type": "non_fast_forward" },
       { "type": "pull_request", "parameters": {
           "dismiss_stale_reviews_on_push": false,
           "require_code_owner_review": false,
           "require_last_push_approval": false,
           "required_approving_review_count": 0,
           "required_review_thread_resolution": true } }
     ]
   }
   ```

   Then create the rule:

   ```sh
   gh api -X POST "repos/$R/rulesets" --input ruleset.json
   ```
