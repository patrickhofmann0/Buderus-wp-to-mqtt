#!/usr/bin/env python3
import json
import os
import re
import subprocess


VERSION = re.compile(r"^v(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$")
MARKER = "automatisches-dependabot-release"
REPOSITORY = os.environ.get("REPOSITORY", "")


def command(*args):
    return subprocess.run(args, check=True, text=True, stdout=subprocess.PIPE).stdout.strip()


def api_pages(path):
    pages = json.loads(command("gh", "api", "--paginate", "--slurp", path))
    return [item for page in pages for item in page]


def latest_version(tags):
    versions = [(tuple(map(int, match.groups())), tag)
                for tag in tags if (match := VERSION.fullmatch(tag))]
    if not versions:
        raise RuntimeError("Kein stabiles Versions-Tag gefunden")
    return max(versions)


def approved_pull_request(pr, sha, comments):
    head = pr["head"]["sha"]
    marker = f"<!-- dependabot-auto-release:{head} -->"
    return (
        pr["user"]["login"] == "dependabot[bot]"
        and pr["base"]["ref"] == "main"
        and pr["merged_at"] is not None
        and pr["merge_commit_sha"] == sha
        and any(c["user"]["login"] == "github-actions[bot]" and c["body"] == marker
                for c in comments)
    )


def dispatch(tag):
    command("gh", "workflow", "run", "build.yml", "--repo", REPOSITORY, "--ref", tag)
    print(f"Build für {tag} gestartet")


def resume_release(tag):
    if command("git", "for-each-ref", "--format=%(contents:subject)", f"refs/tags/{tag}") != MARKER:
        return False
    releases = api_pages(f"repos/{REPOSITORY}/releases?per_page=100")
    if any(release["tag_name"] == tag for release in releases):
        return False
    sha = command("git", "rev-parse", f"{tag}^{{commit}}")
    runs = json.loads(command(
        "gh", "run", "list", "--repo", REPOSITORY, "--workflow", "build.yml",
        "--event", "workflow_dispatch", "--limit", "100", "--json", "headSha,status",
    ))
    if any(run["headSha"] == sha and run["status"] != "completed" for run in runs):
        print(f"Build für {tag} läuft bereits")
    else:
        dispatch(tag)
    return True


def main():
    if not REPOSITORY:
        raise RuntimeError("REPOSITORY ist nicht gesetzt")
    command("git", "fetch", "--tags", "origin", "+refs/heads/main:refs/remotes/origin/main")
    tags = command("git", "tag", "--list").splitlines()
    (major, minor, patch), base = latest_version(tags)
    command("git", "merge-base", "--is-ancestor", base, "origin/main")
    if resume_release(base):
        return

    commits = command("git", "rev-list", "--first-parent", "--reverse", f"{base}..origin/main").splitlines()
    target = None
    for sha in commits:
        prs = api_pages(f"repos/{REPOSITORY}/commits/{sha}/pulls?per_page=100")
        for pr in prs:
            if pr["user"]["login"] != "dependabot[bot]" or pr["merge_commit_sha"] != sha:
                continue
            comments = api_pages(f"repos/{REPOSITORY}/issues/{pr['number']}/comments?per_page=100")
            if approved_pull_request(pr, sha, comments):
                target = sha
                break

    if target is None:
        print("Kein freigegebenes Dependabot-Update seit dem letzten Release")
        return

    tag = f"v{major}.{minor}.{patch + 1}"
    command("git", "config", "user.name", "github-actions[bot]")
    command("git", "config", "user.email", "41898282+github-actions[bot]@users.noreply.github.com")
    command("git", "tag", "-a", tag, target, "-m", MARKER)
    command("git", "push", "origin", f"refs/tags/{tag}")
    dispatch(tag)


if __name__ == "__main__":
    main()
