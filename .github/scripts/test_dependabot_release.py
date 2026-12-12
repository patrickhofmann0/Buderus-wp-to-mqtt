import importlib.util
import os
import subprocess
import tempfile
import textwrap
import unittest
from pathlib import Path
from unittest.mock import patch


spec = importlib.util.spec_from_file_location(
    "dependabot_release", Path(__file__).with_name("dependabot-release.py")
)
release = importlib.util.module_from_spec(spec)
spec.loader.exec_module(release)


class ReleaseTest(unittest.TestCase):
    def test_only_highest_stable_tag_updates_moving_tags(self):
        workflow = (Path(__file__).parents[1] / "workflows" / "build.yml").read_text()
        script = workflow.split("id: current\n", 1)[1].split("run: |\n", 1)[1].split("\n      - id: meta", 1)[0]
        script = textwrap.dedent(script)
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            git = root / "git"
            git.write_text(
                "#!/bin/sh\n"
                "printf 'a\\trefs/tags/v1.0.2\\nb\\trefs/tags/v1.0.3\\n"
                "c\\trefs/tags/v9.0.0-rc.1\\n'\n"
            )
            git.chmod(0o755)
            for ref_type, ref, expected in (
                ("tag", "v1.0.2", "current=false"),
                ("tag", "v1.0.3", "current=true"),
                ("tag", "v9.0.0-rc.1", "current=false"),
                ("branch", "main", "current=false"),
            ):
                output = root / "output"
                output.write_text("")
                env = dict(os.environ, PATH=f"{root}:{os.environ['PATH']}",
                           REF_TYPE=ref_type, REF_NAME=ref, GITHUB_OUTPUT=str(output))
                subprocess.run(["bash", "-e", "-o", "pipefail", "-c", script],
                               env=env, check=True)
                self.assertEqual(output.read_text().strip(), expected)

    def test_latest_stable_semver(self):
        self.assertEqual(
            release.latest_version(["v1.9.9", "v1.10.2", "v9.0.0-rc.1", "v01.0.0"]),
            ((1, 10, 2), "v1.10.2"),
        )
        with self.assertRaises(RuntimeError):
            release.latest_version(["v1.0.0-rc.1"])

    def test_approval_is_bound_to_final_head_and_bot(self):
        pr = {
            "user": {"login": "dependabot[bot]"},
            "base": {"ref": "main"},
            "head": {"sha": "abc"},
            "merged_at": "2026-01-01",
            "merge_commit_sha": "merge",
        }
        comments = [{"user": {"login": "github-actions[bot]"},
                     "body": "<!-- dependabot-auto-release:abc -->"}]
        self.assertTrue(release.approved_pull_request(pr, "merge", comments))
        self.assertFalse(release.approved_pull_request(pr, "other", comments))
        comments[0]["body"] = "<!-- dependabot-auto-release:old -->"
        self.assertFalse(release.approved_pull_request(pr, "merge", comments))
        comments[0]["body"] = "<!-- dependabot-auto-release:abc -->"
        comments[0]["user"]["login"] = "someone"
        self.assertFalse(release.approved_pull_request(pr, "merge", comments))

    @patch.object(release, "dispatch")
    @patch.object(release, "api_pages", return_value=[])
    @patch.object(release, "command")
    def test_missing_release_retries_only_without_active_build(self, command, api, dispatch):
        command.side_effect = [release.MARKER, "sha", '[{"headSha":"sha","status":"in_progress"}]']
        self.assertTrue(release.resume_release("v1.2.3"))
        dispatch.assert_not_called()
        command.side_effect = [release.MARKER, "sha", '[{"headSha":"sha","status":"completed"}]']
        self.assertTrue(release.resume_release("v1.2.3"))
        dispatch.assert_called_once_with("v1.2.3")

    @patch.object(release, "dispatch")
    @patch.object(release, "api_pages", return_value=[])
    @patch.object(release, "command")
    def test_retries_stop_after_max_attempts(self, command, api, dispatch):
        failed = '{"headSha":"sha","status":"completed"}'
        other = '{"headSha":"other","status":"completed"}'
        command.side_effect = [release.MARKER, "sha", f"[{failed},{failed},{other}]"]
        self.assertTrue(release.resume_release("v1.2.3"))
        dispatch.assert_called_once_with("v1.2.3")
        dispatch.reset_mock()
        command.side_effect = [release.MARKER, "sha", f"[{failed},{failed},{failed}]"]
        with self.assertRaises(RuntimeError):
            release.resume_release("v1.2.3")
        dispatch.assert_not_called()

    @patch.object(release, "dispatch")
    @patch.object(release, "api_pages", return_value=[{"tag_name": "v1.2.3"}])
    @patch.object(release, "command", return_value=release.MARKER)
    def test_existing_release_is_not_restarted(self, command, api, dispatch):
        self.assertFalse(release.resume_release("v1.2.3"))
        dispatch.assert_not_called()

    def run_main(self, command, api, commits):
        def commands(*args):
            if args[:3] == ("git", "tag", "--list"):
                return "v1.0.1\nv1.1.0-rc.1"
            if args[:2] == ("git", "rev-list"):
                return "\n".join(commits)
            return ""

        def pages(path):
            if "/commits/" in path:
                sha = path.split("/commits/")[1].split("/")[0]
                if sha == "unrelated":
                    return []
                return [{
                    "number": commits.index(sha) + 1,
                    "user": {"login": "patrick" if sha == "develop-merge" else "dependabot[bot]"},
                    "base": {"ref": "main"},
                    "head": {"sha": sha + "-head"},
                    "merged_at": "2026-01-01",
                    "merge_commit_sha": sha,
                }]
            head = commits[int(path.split("/issues/")[1].split("/")[0]) - 1] + "-head"
            return [{"user": {"login": "github-actions[bot]"},
                     "body": f"<!-- dependabot-auto-release:{head} -->"}]

        command.side_effect = commands
        api.side_effect = pages
        release.main()

    @patch.object(release, "dispatch")
    @patch.object(release, "resume_release", return_value=False)
    @patch.object(release, "api_pages")
    @patch.object(release, "command")
    @patch.object(release, "REPOSITORY", "owner/repo")
    def test_multiple_merges_are_bundled_at_latest_approved_commit(self, command, api, resume, dispatch):
        self.run_main(command, api, ["first", "second"])
        command.assert_any_call("git", "tag", "-a", "v1.0.2", "second", "-m", release.MARKER)
        command.assert_any_call("git", "push", "origin", "refs/tags/v1.0.2")
        dispatch.assert_called_once_with("v1.0.2")

    @patch.object(release, "dispatch")
    @patch.object(release, "resume_release", return_value=False)
    @patch.object(release, "api_pages")
    @patch.object(release, "command")
    @patch.object(release, "REPOSITORY", "owner/repo")
    def test_foreign_commits_block_automatic_release(self, command, api, resume, dispatch):
        for commits in (
            ["unrelated", "first"],
            ["first", "unrelated", "second"],
            ["first", "unrelated"],
            ["first", "develop-merge", "second"],
        ):
            with self.subTest(commits=commits):
                command.reset_mock()
                self.run_main(command, api, commits)
                self.assertFalse(any(call.args[:2] == ("git", "tag") and len(call.args) > 2
                                     and call.args[2] == "-a" for call in command.call_args_list))
                dispatch.assert_not_called()

    @patch.object(release, "dispatch")
    @patch.object(release, "resume_release", return_value=False)
    @patch.object(release, "api_pages")
    @patch.object(release, "command")
    @patch.object(release, "REPOSITORY", "owner/repo")
    def test_no_new_commits_creates_no_tag(self, command, api, resume, dispatch):
        self.run_main(command, api, [])
        api.assert_not_called()
        dispatch.assert_not_called()

    def test_creates_one_tag_for_two_merged_updates(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            work = root / "work"
            remote = root / "remote.git"
            work.mkdir()

            def git(*args):
                return subprocess.run(
                    ["git", "-c", "commit.gpgsign=false", *args], cwd=work, check=True, stdout=subprocess.PIPE,
                    stderr=subprocess.PIPE, text=True,
                ).stdout.strip()

            git("init", "--initial-branch=main")
            git("config", "user.name", "Test")
            git("config", "user.email", "test@example.invalid")
            git("init", "--bare", str(remote))
            git("remote", "add", "origin", str(remote))
            (work / "data").write_text("base")
            git("add", "data")
            git("commit", "-m", "base")
            git("tag", "v1.0.1")
            git("push", "origin", "main", "--tags")
            commits = []
            for value in ("first", "second"):
                (work / "data").write_text(value)
                git("commit", "-am", value)
                commits.append(git("rev-parse", "HEAD"))
            git("push", "origin", "main")

            def pages(path):
                if "/commits/" in path:
                    sha = path.split("/commits/")[1].split("/")[0]
                    return [{
                        "number": commits.index(sha) + 1,
                        "user": {"login": "dependabot[bot]"},
                        "base": {"ref": "main"}, "head": {"sha": sha},
                        "merged_at": "2026-01-01", "merge_commit_sha": sha,
                    }]
                sha = commits[int(path.split("/issues/")[1].split("/")[0]) - 1]
                return [{"user": {"login": "github-actions[bot]"},
                         "body": f"<!-- dependabot-auto-release:{sha} -->"}]

            original = os.getcwd()
            try:
                os.chdir(work)
                with patch.object(release, "REPOSITORY", "owner/repo"), \
                        patch.object(release, "api_pages", side_effect=pages), \
                        patch.object(release, "dispatch") as dispatch:
                    release.main()
                self.assertEqual(git("rev-parse", "v1.0.2^{}"), commits[-1])
                self.assertEqual(git("ls-remote", "--tags", "origin", "v1.0.2").split()[1],
                                 "refs/tags/v1.0.2")
                dispatch.assert_called_once_with("v1.0.2")
            finally:
                os.chdir(original)


if __name__ == "__main__":
    unittest.main()
