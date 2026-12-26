import os
import unittest
import re
from unittest.mock import patch

from build_sources import ROOT, covered, filter_gaps, go_builds, module_directories, wrong_builder


class BuildSourcesTest(unittest.TestCase):
    def test_missing_go_and_failed_go_list_fail_with_the_reason(self):
        with patch.dict(os.environ, {"PATH": ""}), self.assertRaisesRegex(AssertionError, "go is not on PATH"):
            module_directories({}, "", ["./deploy/images/healthcheck"])
        with self.assertRaisesRegex(AssertionError, "(?s)go list failed.*no-such-package"):
            module_directories({}, "", ["./no-such-package"])

    def test_every_go_build_stage_copies_the_packages_it_imports(self):
        checked = set()
        for containerfile in sorted((ROOT / "deploy/images").glob("*Containerfile")):
            for copied, env, tags, packages, *_ in go_builds(containerfile.read_text()):
                checked.add(containerfile.name)
                with self.subTest(containerfile=containerfile.name, packages=packages):
                    needed = ["go.mod", "go.sum", *module_directories(env, tags, packages)]
                    self.assertEqual([path for path in needed if not covered(path, copied)], [])
        self.assertLessEqual({"queryembed.Containerfile", "server.Containerfile"}, checked)

    def test_queryembed_job_runs_for_every_image_and_test_source(self):
        workflow = (ROOT / ".github/workflows/ci.yml").read_text()
        job = workflow.split("\n  queryembed:\n", 1)[1].split("\n  opentofu:\n", 1)[0]
        [(tags, package)] = re.findall(r"(?m)^      - run: go test -race -tags (\S+) (\S+)$", job)
        needed = set(module_directories({}, tags, [package], test=True))
        text = (ROOT / "deploy/images/queryembed.Containerfile").read_text()
        for build in go_builds(text):
            needed.update([*build.copied, *module_directories(build.env, build.tags, build.packages)])
        self.assertEqual(filter_gaps(workflow, "queryembed", needed), [])

    def test_builder_go_matches_what_each_image_must_build_with(self):
        self.assertEqual(wrong_builder("server.Containerfile", "1.27.3"), "1.27.5")
        self.assertIsNone(wrong_builder("server.Containerfile", "1.27.5"))
        self.assertEqual(wrong_builder("queryembed.Containerfile", "1.27.5"), "1.27.3")
        self.assertIsNone(wrong_builder("queryembed.Containerfile", "1.27.3"))
        for containerfile in sorted((ROOT / "deploy/images").glob("*Containerfile")):
            for build in go_builds(containerfile.read_text()):
                with self.subTest(containerfile=containerfile.name):
                    self.assertIsNone(wrong_builder(containerfile.name, build.go))


if __name__ == "__main__":
    unittest.main()
