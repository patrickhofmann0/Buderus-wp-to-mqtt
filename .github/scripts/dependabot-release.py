#!/usr/bin/env python3
import json
import os
import re
import subprocess


VERSION = re.compile(r"^v(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)$")
MARKER = "automatisches-dependabot-release"
MAX_ATTEMPTS = 3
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


def approved_commit(sha):
    for pr in api_pages(f"repos/{REPOSITORY}/commits/{sha}/pulls?per_page=100"):
        if pr["user"]["login"] != "dependabot[bot]" or pr["merge_commit_sha"] != sha:
            continue
        comments = api_pages(f"repos/{REPOSITORY}/issues/{pr['number']}/comments?per_page=100")
        if approved_pull_request(pr, sha, comments):
            return True
    return False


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
    runs = [run for run in json.loads(command(
        "gh", "run", "list", "--repo", REPOSITORY, "--workflow", "build.yml",
        "--event", "workflow_dispatch", "--limit", "100", "--json", "headSha,status",
    )) if run["headSha"] == sha]
    if any(run["status"] != "completed" for run in runs):
        print(f"Build für {tag} läuft bereits")
    elif len(runs) >= MAX_ATTEMPTS:
        # Bewusst ein Fehler: Der Lauf bleibt rot, bis das Release manuell nachgeholt,
        # das Tag gelöscht oder ein neueres Versions-Tag erstellt wurde.
        raise RuntimeError(
            f"Build für {tag} ist {len(runs)}-mal ohne Release beendet worden; "
            "kein weiterer automatischer Versuch"
        )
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
    if not commits:
        print("Keine neuen Commits seit dem letzten Release")
        return
    # Nur releasen, wenn main seit dem letzten Tag ausschließlich freigegebene Dependabot-Updates
    # enthält. Eigene Änderungen (z. B. ein Merge von develop) werden nur manuell veröffentlicht.
    for sha in commits:
        if not approved_commit(sha):
            print(f"Commit {sha} ist kein freigegebenes Dependabot-Update; "
                  f"kein automatisches Release, bis {base} durch ein manuelles Release abgelöst ist")
            return
    target = commits[-1]

    tag = f"v{major}.{minor}.{patch + 1}"
    command("git", "config", "user.name", "github-actions[bot]")
    command("git", "config", "user.email", "41898282+github-actions[bot]@users.noreply.github.com")
    command("git", "tag", "-a", tag, target, "-m", MARKER)
    command("git", "push", "origin", f"refs/tags/{tag}")
    dispatch(tag)


if __name__ == "__main__":
    main()
