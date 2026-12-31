"""Unit tests for `prepare_external_benchmark.py` and `compare_detectors.py`.

Pure-Python tests run even without GPU / ML packages installed (verifying metrics, label
resolution, custom HF spec parsing, dataset preparation, stratified sampling, leakage
exclusion, resumable caching, McNemar significance test, and Markdown/CSV/JSON reporting).
PyTorch-specific tests additionally verify Fast-DetectGPT curvature math and tokenizer affix
probing when `torch` is available.
"""

from __future__ import annotations

import csv
import json
import math
from pathlib import Path
import sys
import tempfile
import unittest
from unittest import mock

FINETUNE_DIR = Path(__file__).resolve().parent
DETECTOR_DIR = FINETUNE_DIR.parent
for _p in (str(FINETUNE_DIR), str(DETECTOR_DIR)):
    if _p not in sys.path:
        sys.path.insert(0, _p)

import compare_detectors as cd  # noqa: E402
import prepare_external_benchmark as peb  # noqa: E402


def _has_torch() -> bool:
    try:
        import torch  # noqa: F401
        return True
    except ImportError:
        return False


class MetricsAndLabelResolutionTests(unittest.TestCase):
    def test_resolve_label_mapping_variants(self) -> None:
        # 1. Standard Human=0, ChatGPT=1
        info = cd.resolve_label_mapping({0: "Human", 1: "ChatGPT"}, num_labels=2)
        self.assertEqual(info["mode"], "softmax")
        self.assertEqual(info["human_indices"], [0])
        self.assertEqual(info["ai_indices"], [1])

        # 2. Inverted AI=0, Human=1 (e.g. SemEval-2026 Task 13 Subtask A style!)
        inv = cd.resolve_label_mapping({0: "Machine-Generated", 1: "Human-Written"}, num_labels=2)
        self.assertEqual(inv["human_indices"], [1])
        self.assertEqual(inv["ai_indices"], [0])

        # 3. 4-class Droid-style labels including HUMAN_GENERATED & MACHINE_HUMANIZED
        four = cd.resolve_label_mapping(
            {
                0: "HUMAN_GENERATED",
                1: "MACHINE_GENERATED",
                2: "MACHINE_REFINED",
                3: "MACHINE_HUMANIZED_ADVERSARIAL",
            },
            num_labels=4,
        )
        self.assertEqual(four["human_indices"], [0])
        self.assertEqual(four["ai_indices"], [1, 2, 3])

        # 4. Generic LABEL_0 / LABEL_1 fallback
        gen = cd.resolve_label_mapping({0: "LABEL_0", 1: "LABEL_1"}, num_labels=2, default_ai_idx=1)
        self.assertEqual(gen["ai_indices"], [1])
        self.assertEqual(gen["human_indices"], [0])

        # 5. Single-logit sigmoid model
        sig = cd.resolve_label_mapping({0: "LABEL_0"}, num_labels=1)
        self.assertEqual(sig["mode"], "sigmoid")
        self.assertEqual(sig["ai_indices"], [0])

    def test_ranking_and_low_fpr_metrics(self) -> None:
        # Perfect separation: 100 humans in [0.01..0.40], 100 AIs in [0.60..0.99]
        labels = [0] * 100 + [1] * 100
        scores = [0.01 + 0.003 * i for i in range(100)] + [0.60 + 0.003 * i for i in range(100)]
        self.assertAlmostEqual(cd.compute_roc_auc(labels, scores), 1.0, places=6)
        self.assertAlmostEqual(cd.compute_pr_auc(labels, scores), 1.0, places=6)
        self.assertAlmostEqual(cd.compute_tpr_at_fpr(labels, scores, 0.01), 1.0, places=6)
        self.assertAlmostEqual(cd.compute_tpr_at_fpr(labels, scores, 0.05), 1.0, places=6)
        best_f1, _ = cd.compute_best_macro_f1(labels, scores)
        self.assertAlmostEqual(best_f1, 1.0, places=6)

        # Partial overlap: 2 humans have very high scores (0.95, 0.96), out of 100 humans
        # At max_fpr=0.01 (at most 1 human FP allowed), scores above 0.95 capture AIs > 0.95.
        h_scores = [0.10] * 98 + [0.95, 0.96]
        a_scores = [0.99] * 40 + [0.80] * 60
        l2 = [0] * 100 + [1] * 100
        s2 = h_scores + a_scores
        self.assertAlmostEqual(cd.compute_tpr_at_fpr(l2, s2, 0.01), 0.40, places=6)
        # At max_fpr=0.05 (up to 5 human FPs allowed), all 100 AIs (score >= 0.80) have only 2 human FPs (2% <= 5%)
        self.assertAlmostEqual(cd.compute_tpr_at_fpr(l2, s2, 0.05), 1.0, places=6)

    def test_mcnemar_test(self) -> None:
        # Large discordant sample -> chi2 continuity corrected
        ref = {f"S{i}": (1, 1) for i in range(100)}
        other = {f"S{i}": (1, 1 if i < 60 else 0) for i in range(100)}
        stat = cd.mcnemar_test(ref, other)
        self.assertIsNotNone(stat)
        self.assertEqual(stat["ref_only_correct_b"], 40)
        self.assertEqual(stat["other_only_correct_c"], 0)
        self.assertEqual(stat["method"], "chi2_continuity_corrected")
        self.assertLess(stat["p_value"], 1e-6)

        # Small discordant sample -> exact binomial
        ref_small = {f"S{i}": (0, 0) for i in range(10)}
        other_small = {f"S{i}": (0, 0 if i < 2 else 1) for i in range(10)}
        stat_small = cd.mcnemar_test(ref_small, other_small)
        self.assertEqual(stat_small["method"], "exact_binomial")
        self.assertAlmostEqual(stat_small["p_value"], 2.0 * (0.5 ** 8), places=6)

    def test_parse_custom_hf_spec(self) -> None:
        spec = cd.parse_custom_hf_spec("my_unix=org/repo@sub/dir:ai_idx=0:max_tokens=256", 1)
        self.assertEqual(spec.key, "my_unix")
        self.assertEqual(spec.repo_id, "org/repo")
        self.assertEqual(spec.subfolder, "sub/dir")
        self.assertEqual(spec.default_ai_label_idx, 0)
        self.assertEqual(spec.max_tokens, 256)

    def test_coder_whitespace_normalization(self) -> None:
        raw = "\r\n\r\ndef foo():\r\n\treturn 1   \r\n\r\n"
        self.assertEqual(cd.normalize_coder_whitespace(raw), "def foo():\n    return 1")

    def test_select_inference_filenames_prefers_safetensors(self) -> None:
        files = [
            "README.md",
            ".gitattributes",
            "config.json",
            "tokenizer.json",
            "tokenizer_config.json",
            "vocab.json",
            "merges.txt",
            "model.safetensors",
            "pytorch_model.bin",
            "tf_model.h5",
            "training_args.bin",
        ]
        selected = cd._select_inference_filenames(files)
        self.assertIn("model.safetensors", selected)
        self.assertNotIn("pytorch_model.bin", selected)
        self.assertNotIn("tf_model.h5", selected)
        self.assertNotIn("README.md", selected)

        # Fallback to pytorch_model.bin when no safetensors exist
        bin_only = ["config.json", "spm.model", "pytorch_model.bin", "README.md"]
        selected_bin = cd._select_inference_filenames(bin_only)
        self.assertEqual(selected_bin, ["config.json", "pytorch_model.bin", "spm.model"])

    def test_ensure_local_hf_model_direct_download_and_cache(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            cache_dir = Path(tmp) / "coder-unixcoder"
            downloaded_calls: list[str] = []

            def _fake_download(repo_id, revision, remote_rel_path, dest, *, optional=False, max_retries=4):
                downloaded_calls.append(remote_rel_path)
                dest.parent.mkdir(parents=True, exist_ok=True)
                if dest.suffix == ".json":
                    dest.write_text('{"model_type": "roberta"}', encoding="utf-8")
                elif dest.suffix == ".safetensors":
                    import struct

                    header = json.dumps({"w": {"dtype": "F32", "shape": [256], "data_offsets": [0, 1024]}}).encode("utf-8")
                    dest.write_bytes(struct.pack("<Q", len(header)) + header + (b"\x00" * 1024))
                else:
                    dest.write_bytes(b"\x00" * 4096)
                return True

            with mock.patch.object(
                cd,
                "_list_repo_dir_files",
                return_value=["config.json", "tokenizer.json", "model.safetensors", "README.md"],
            ), mock.patch.object(cd, "_direct_download_repo_file", side_effect=_fake_download):
                out = cd.ensure_local_hf_model("mparts/CODer-unixcoder", cache_dir, subfolder="seed3/binary")
                self.assertEqual(out, cache_dir)
                self.assertEqual(
                    downloaded_calls,
                    ["seed3/binary/config.json", "seed3/binary/model.safetensors", "seed3/binary/tokenizer.json"],
                )
                self.assertTrue((cache_dir / "config.json").is_file())
                self.assertTrue((cache_dir / "model.safetensors").is_file())

                # Second call must reuse cache with zero downloads
                downloaded_calls.clear()
                out2 = cd.ensure_local_hf_model("mparts/CODer-unixcoder", cache_dir, subfolder="seed3/binary")
                self.assertEqual(out2, cache_dir)
                self.assertEqual(downloaded_calls, [])

                # Truncating cached safetensors must be detected & repaired automatically
                st_path = cache_dir / "model.safetensors"
                st_path.write_bytes(st_path.read_bytes()[:200])
                self.assertFalse(cd._validate_safetensors_file(st_path))
                downloaded_calls.clear()
                cd.ensure_local_hf_model("mparts/CODer-unixcoder", cache_dir, subfolder="seed3/binary")
                self.assertIn("seed3/binary/model.safetensors", downloaded_calls)
                self.assertTrue(cd._validate_safetensors_file(st_path))


class ExternalBenchmarkPrepTests(unittest.TestCase):
    def test_prepare_codemirage_end_to_end_with_leakage_exclusion(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            csv_path = root / "test.csv"
            excl_jsonl = root / "train_exclude.jsonl"
            out_dir = root / "out_cm"

            leaked_code = "def leaked_solution(n):\n    return sum(range(n))\n"
            excl_jsonl.write_text(json.dumps({"code": leaked_code}) + "\n", encoding="utf-8")

            with csv_path.open("w", encoding="utf-8", newline="") as fh:
                writer = csv.DictWriter(fh, fieldnames=["code", "language", "source", "variant"])
                writer.writeheader()
                # Add leaked human code (should be dropped!)
                writer.writerow({
                    "code": leaked_code,
                    "language": "Python",
                    "source": "Human",
                    "variant": "N/A",
                })
                # Add valid human & AI samples across languages and variants
                for i in range(12):
                    lang = ("Python", "CPP", "Java", "Go")[i % 4]
                    writer.writerow({
                        "code": f"// human sample {i}\nint solve_h_{i}(int x) {{ return x + {i}; }}\n",
                        "language": lang,
                        "source": "Human",
                        "variant": "N/A",
                    })
                    gen = ("deepseek-r1", "claude-3.5-haiku", "o3-mini")[i % 3]
                    var = "Normal" if i % 2 == 0 else "Paraphrased"
                    writer.writerow({
                        "code": f"// ai sample {i} by {gen}\nint solve_a_{i}(int x) {{ return x * 2 + {i}; }}\n",
                        "language": lang,
                        "source": gen,
                        "variant": var,
                    })
                # Add filtered-out language (Ruby)
                writer.writerow({
                    "code": "def ruby_fn(x)\n  x + 12345678901234567890\nend\n",
                    "language": "Ruby",
                    "source": "Human",
                    "variant": "N/A",
                })

            rc = peb.main([
                "--dataset", "codemirage",
                "--local-csv", str(csv_path),
                "--languages", "cpp,python,java,go",
                "--max-samples", "16",
                "--exclude-jsonl", str(excl_jsonl),
                "--output-dir", str(out_dir),
            ])
            self.assertEqual(rc, 0)
            out_jsonl = out_dir / "test.jsonl"
            self.assertTrue(out_jsonl.is_file())
            rows = [json.loads(line) for line in out_jsonl.read_text(encoding="utf-8").splitlines() if line.strip()]
            self.assertEqual(len(rows), 16)
            self.assertEqual(sum(1 for r in rows if r["label"] == 0), 8)
            self.assertEqual(sum(1 for r in rows if r["label"] == 1), 8)
            self.assertTrue(all(r["language"] in {"cpp", "python", "java", "go"} for r in rows))
            self.assertTrue(all("leaked_solution" not in r["code"] for r in rows))
            summary = json.loads((out_dir / "dataset_summary.json").read_text(encoding="utf-8"))
            self.assertEqual(summary["filter_stats"]["excluded_leakage"], 1)
            self.assertEqual(summary["filter_stats"]["filtered_language"], 1)

    def test_prepare_aigcodeset_end_to_end(self) -> None:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            h_csv = root / "human.csv"
            a_csv = root / "ai.csv"
            out_dir = root / "out_aig"

            with h_csv.open("w", encoding="utf-8", newline="") as fh:
                writer = csv.DictWriter(fh, fieldnames=["problem_id", "submission_id", "LLM", "status_in_folder", "code", "label"])
                writer.writeheader()
                for i in range(6):
                    writer.writerow({
                        "problem_id": f"p{i:05d}",
                        "submission_id": f"s{i:05d}",
                        "LLM": "Human",
                        "status_in_folder": "accepted",
                        "code": f"def human_solve_{i}(n):\n    ans = 0\n    for k in range(n): ans += k + {i}\n    return ans\n",
                        "label": "0",
                    })
            with a_csv.open("w", encoding="utf-8", newline="") as fh:
                writer = csv.DictWriter(fh, fieldnames=["problem_id", "submission_id", "LLM", "status", "code", "label"])
                writer.writeheader()
                for i in range(6):
                    writer.writerow({
                        "problem_id": f"p{i:05d}",
                        "submission_id": "unrelated" if i % 2 == 0 else f"s{i:05d}",
                        "LLM": ("CODESTRAL", "GEMINI", "LLAMA")[i % 3],
                        "status": "generate" if i % 2 == 0 else "wrong",
                        "code": f"def ai_solve_{i}(n):\n    return n * (n - 1) // 2 + {i} * n\n",
                        "label": "1",
                    })

            rc = peb.main([
                "--dataset", "aigcodeset",
                "--local-human-csv", str(h_csv),
                "--local-ai-csv", str(a_csv),
                "--max-samples", "10",
                "--output-dir", str(out_dir),
            ])
            self.assertEqual(rc, 0)
            rows = [json.loads(l) for l in (out_dir / "test.jsonl").read_text(encoding="utf-8").splitlines() if l.strip()]
            self.assertEqual(len(rows), 10)
            self.assertEqual(sum(1 for r in rows if r["label"] == 0), 5)
            self.assertEqual(sum(1 for r in rows if r["label"] == 1), 5)
            self.assertTrue(all(r["language"] == "python" for r in rows))

    def test_prepare_system_seed_from_repo_fixture(self) -> None:
        seed_path = peb.DEFAULT_SYSTEM_SEED_PATH
        if not seed_path.is_file():
            self.skipTest(f"Fixture not present: {seed_path}")
        with tempfile.TemporaryDirectory() as tmp:
            out_all = Path(tmp) / "all"
            out_ood = Path(tmp) / "ood"

            rc1 = peb.main([
                "--dataset", "system_seed",
                "--languages", "all",
                "--output-dir", str(out_all),
            ])
            self.assertEqual(rc1, 0)
            rows_all = [json.loads(l) for l in (out_all / "test.jsonl").read_text(encoding="utf-8").splitlines() if l.strip()]
            self.assertGreaterEqual(len(rows_all), 300)
            self.assertTrue(all(r["label"] in (0, 1) for r in rows_all))

            rc2 = peb.main([
                "--dataset", "system_seed",
                "--languages", "all",
                "--exclude-droid-course",
                "--output-dir", str(out_ood),
            ])
            self.assertEqual(rc2, 0)
            rows_ood = [json.loads(l) for l in (out_ood / "test.jsonl").read_text(encoding="utf-8").splitlines() if l.strip()]
            self.assertLess(len(rows_ood), len(rows_all))
            self.assertTrue(all("droidcollection" not in r["domain"].lower() for r in rows_ood))


class CompareDetectorsPipelineTests(unittest.TestCase):
    def test_compare_runner_resume_fault_tolerance_and_reports(self) -> None:
        """End-to-end mocked benchmark verifying reporting, McNemar, caching, and continue-on-error."""
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            data_path = root / "bench.jsonl"
            out_dir = root / "out_cmp"

            sample_rows = []
            for i in range(20):
                is_ai = i >= 10
                lang = "python" if i % 2 == 0 else "cpp"
                sample_rows.append({
                    "sample_id": f"T{i:03d}",
                    "code": f"{'# AI' if is_ai else '# HUMAN'} sample {i}\nprint({i})\n",
                    "label": 1 if is_ai else 0,
                    "raw_label": "AI_NORMAL" if is_ai else "HUMAN_GENERATED",
                    "language": lang,
                    "generator": "deepseek-r1" if is_ai else "human",
                    "bucket": "normal" if is_ai else "human",
                })
            data_path.write_text("\n".join(json.dumps(r) for r in sample_rows) + "\n", encoding="utf-8")

            build_calls: list[str] = []

            class _FakeDetector(cd.BaseDetector):
                def predict(self, code: str, language: str) -> dict:
                    is_ai_code = "# AI" in code
                    if self.spec.key == "ours":
                        p = 0.95 if is_ai_code else 0.05
                    elif self.spec.key == "chatgpt-roberta":
                        # Weak baseline that misclassifies half of human code
                        p = 0.85 if is_ai_code else (0.75 if "sample 0" in code or "sample 2" in code else 0.25)
                    else:
                        p = 0.5
                    return {"ai_score": p, "raw_score": p, "total_tokens": 12, "chunk_count": 1}

            def _fake_build(spec, args, device, device_name):
                build_calls.append(spec.key)
                if spec.key == "coder-unixcoder":
                    raise RuntimeError("simulated offline hub failure")
                return _FakeDetector(spec)

            fake_torch = mock.MagicMock()
            fake_torch.cuda.is_available.return_value = False

            with mock.patch.object(cd, "build_detector", side_effect=_fake_build), \
                 mock.patch.object(cd, "resolve_torch_device", return_value=("cpu", "MockCPU")), \
                 mock.patch.dict(sys.modules, {"torch": fake_torch}):
                # Run 1: ours + chatgpt-roberta succeed; coder-unixcoder fails gracefully
                rc1 = cd.main([
                    "--input", str(data_path),
                    "--models", "ours,coder-unixcoder,chatgpt-roberta",
                    "--output-dir", str(out_dir),
                ])
                self.assertEqual(rc1, 0)
                self.assertEqual(build_calls, ["ours", "coder-unixcoder", "chatgpt-roberta"])

                summary = json.loads((out_dir / "comparison_summary.json").read_text(encoding="utf-8"))
                self.assertIn("ours", summary["models"])
                self.assertIn("chatgpt-roberta", summary["models"])
                self.assertEqual(len(summary["failed_models"]), 1)
                self.assertEqual(summary["failed_models"][0]["key"], "coder-unixcoder")
                self.assertEqual(summary["models"]["ours"]["overall"]["binary_metrics"]["accuracy"], 1.0)
                self.assertIn("chatgpt-roberta", summary["mcnemar_vs_ours"])
                self.assertTrue((out_dir / "comparison_report.md").is_file())
                self.assertTrue((out_dir / "comparison_table.csv").is_file())

                # Run 2: resume should skip already-completed `ours` and `chatgpt-roberta`!
                build_calls.clear()
                rc2 = cd.main([
                    "--input", str(data_path),
                    "--models", "ours,chatgpt-roberta",
                    "--output-dir", str(out_dir),
                ])
                self.assertEqual(rc2, 0)
                self.assertEqual(build_calls, [])

    @unittest.skipUnless(_has_torch(), "requires torch")
    def test_fast_detectgpt_curvature_math(self) -> None:
        import torch

        # High-probability tokens under the model -> positive curvature; low-probability tokens -> negative.
        vocab = 20
        seq = 12
        logits = torch.zeros(1, seq, vocab)
        logits[:, :, 0] = 4.0  # Token 0 is strongly favored by the LM
        ai_labels = torch.zeros(1, seq, dtype=torch.long)
        human_labels = torch.ones(1, seq, dtype=torch.long)

        d_ai = cd.compute_fast_detectgpt_curvature(logits, logits, ai_labels)
        d_human = cd.compute_fast_detectgpt_curvature(logits, logits, human_labels)
        self.assertTrue(math.isfinite(d_ai) and math.isfinite(d_human))
        self.assertGreater(d_ai, d_human)
        self.assertGreater(d_ai, 0.0)
        self.assertLess(d_human, 0.0)


if __name__ == "__main__":
    unittest.main()
