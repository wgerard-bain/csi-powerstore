# Commit Skill

Use this skill whenever you need to create a git commit in this repository. This skill handles shell escaping issues specific to this environment that cause heredocs and complex quoting to fail with `exec_scmb_expand_args` errors.

**ALWAYS use this skill instead of the default commit approach** - the standard heredoc method (`git commit -m "$(cat <<'EOF'..."`) will fail in this environment.

## Usage

`/commit` - Stage changes and create a commit with a properly formatted message
`/commit <message>` - Create a commit with the specified message

## When to Use

- After completing any code changes that should be committed
- When the user asks to "commit", "save changes", or "create a commit"
- After implementing a feature, fixing a bug, or making any tracked changes

## Instructions

When creating commits in this repository, follow these steps to avoid shell escaping issues:

### Step 1: Check Status and Diff

```bash
git -C /Users/70824/cases/dell/demo/csi-powerstore status
git -C /Users/70824/cases/dell/demo/csi-powerstore diff
```

### Step 2: Stage Files

Stage files individually or by pattern:

```bash
git -C /Users/70824/cases/dell/demo/csi-powerstore add <file1> <file2>
```

### Step 3: Create Commit

**IMPORTANT**: This environment has shell escaping issues with heredocs and complex quoting. Use simple double-quoted strings with embedded newlines:

```bash
git -C /Users/70824/cases/dell/demo/csi-powerstore commit -m "Subject line (50 chars max)

Body paragraph explaining the change. Can be multiple
lines separated by actual newlines in the string.

Co-Authored-By: Claude Opus 4.5 <noreply@anthropic.com>"
```

### Commit Message Format

Follow the project's existing style (simple, direct messages):

```
<type>: <subject>

<body - optional, explains why not what>

Co-Authored-By: Claude Opus 4.5 <noreply@anthropic.com>
```

**Types observed in this repo:**
- No prefix for most changes (e.g., "CSM Release v1.15.1 changes")
- "Update" for modifications
- "Delete/Remove" for deletions
- "Add" for new features

### What NOT to Do

1. **Don't use heredocs** - They fail with `exec_scmb_expand_args` errors:
   ```bash
   # DON'T DO THIS - will fail
   git commit -m "$(cat <<'EOF'
   message
   EOF
   )"
   ```

2. **Don't use `cd && git`** - Use `git -C <path>` instead:
   ```bash
   # DON'T DO THIS
   cd /path && git commit -m "message"

   # DO THIS
   git -C /path commit -m "message"
   ```

3. **Don't chain with `&&` before git** - The shell has issues:
   ```bash
   # May fail due to shell issues
   rm file && git add .

   # Safer - separate commands
   git -C /path add file1 file2
   git -C /path commit -m "message"
   ```

### Verification

After committing, verify with:

```bash
git -C /Users/70824/cases/dell/demo/csi-powerstore log --oneline -3
git -C /Users/70824/cases/dell/demo/csi-powerstore show --stat HEAD
```
