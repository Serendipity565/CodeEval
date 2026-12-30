"""Unit and integration tests for the ModernBERT binary detector pipeline.

Verifies:
  1. `prepare_droidcollection.py`: schema auto-detection (PascalCase + HF ClassLabel ints),
     4-class -> binary label mapping, deduplication, external leakage exclusion, split carving,
     and Parquet / JSONL output integrity.
  2. `train_modernbert.py`: BatchHardSoftMarginTripletLoss correctness, single-class batch safety,
     duplicate-embedding finite gradients, ModernBertBinaryClassifier export.
  3. `detector/engine.py` & `detector/download_models.py`: loading exported local ModernBERT-large
     checkpoint, automatic `calibration.json` temperature scaling equivalence, and offline
     verification in `download_models.py`.
"""

from __future__ import annotations

import json
from pathlib import Path
import sys
import tempfile
import unittest

FINETUNE_DIR = Path(__file__).resolve().parent
DETECTOR_DIR = FINETUNE_DIR.parent
for p in (str(FINETUNE_DIR), str(DETECTOR_DIR)):
    if p not in sys.path:
        sys.path.insert(0, p)


def _has_ml_deps() -> bool:
    try:
        import pyarrow  # noqa: F401
        import torch  # noqa: F401
        import transformers  # noqa: F401
        return True
    except ImportError:
        return False


@unittest.skipUnless(_has_ml_deps(), "requires torch, transformers, pyarrow (run with `uv run`)")
class ModernBertPipelineTests(unittest.TestCase):
    def test_triplet_loss_gradients_and_edge_cases(self) -> None:
        import torch
        from train_modernbert import BatchHardSoftMarginTripletLoss

        loss_fn = BatchHardSoftMarginTripletLoss()

        # 1. Mixed batch with clear separation vs overlapping embeddings
        emb = torch.randn(8, 32, requires_grad=True)
        labels = torch.tensor([0, 0, 0, 0, 1, 1, 1, 1])
        loss = loss_fn(emb, labels)
        self.assertTrue(torch.isfinite(loss).item())
        self.assertGreater(loss.item(), 0.0)
        loss.backward()
        self.assertTrue(torch.isfinite(emb.grad).all().item())

        # 2. Identical duplicate embeddings must NOT produce NaN gradients
        dup = torch.ones(4, 16, requires_grad=True)
        dup_labels = torch.tensor([0, 0, 1, 1])
        dup_loss = loss_fn(dup, dup_labels)
        self.assertTrue(torch.isfinite(dup_loss).item())
        dup_loss.backward()
        self.assertTrue(torch.isfinite(dup.grad).all().item())

        # 3. Single-class micro-batch safely returns 0 without error
        single = torch.randn(6, 16, requires_grad=True)
        single_labels = torch.ones(6, dtype=torch.long)
        zero_loss = loss_fn(single, single_labels)
        self.assertEqual(zero_loss.item(), 0.0)

        # 4. Tiny batch (<3 items) safely returns 0
        tiny = torch.randn(2, 16)
        self.assertEqual(loss_fn(tiny, torch.tensor([0, 1])).item(), 0.0)

    def test_prepare_droidcollection_end_to_end(self) -> None:
        import pyarrow as pa
        import pyarrow.parquet as pq
        import prepare_droidcollection as pdc

        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            raw_dir = root / "raw"
            out_dir = root / "out"
            raw_dir.mkdir()

            # Build synthetic Parquet mimicking Hugging Face DroidCollection with ClassLabel metadata
            hf_meta = {
                "info": {
                    "features": {
                        "Label": {
                            "_type": "ClassLabel",
                            "names": [
                                "HUMAN_GENERATED",
                                "MACHINE_GENERATED",
                                "MACHINE_REFINED",
                                "MACHINE_GENERATED_ADVERSARIAL",
                            ],
                        }
                    }
                }
            }
            schema = pa.schema(
                [
                    pa.field("Code", pa.string()),
                    pa.field("Label", pa.int64()),
                    pa.field("Language", pa.string()),
                    pa.field("Generator", pa.string()),
                    pa.field("Model_Family", pa.string()),
                    pa.field("Source", pa.string()),
                ],
                metadata={b"huggingface": json.dumps(hf_meta).encode("utf-8")},
            )

            codes, labels, langs, gens, fams, srcs = [], [], [], [], [], []
            for i in range(40):
                lbl = i % 4
                lang = ("C++", "Python", "Java", "Go")[i % 4]
                codes.append(f"// sample {i}\nint fn_{i}(int x) {{ return x + {i}; }}\n")
                labels.append(lbl)
                langs.append(lang)
                gens.append("human" if lbl == 0 else f"llm-{lbl}")
                fams.append("human" if lbl == 0 else f"family-{lbl}")
                srcs.append("codecontests")

            # Add one duplicate and one external-excluded sample
            codes.append(codes[0])  # exact duplicate of sample 0
            labels.append(0)
            langs.append("C++")
            gens.append("human")
            fams.append("human")
            srcs.append("codecontests")

            excluded_code = "def leaked_problem():\n    return 42\n"
            codes.append(excluded_code)
            labels.append(0)
            langs.append("Python")
            gens.append("human")
            fams.append("human")
            srcs.append("codecontests")

            tbl = pa.table(
                {
                    "Code": codes,
                    "Label": labels,
                    "Language": langs,
                    "Generator": gens,
                    "Model_Family": fams,
                    "Source": srcs,
                },
                schema=schema,
            )
            pq.write_table(tbl, raw_dir / "train-00000-of-00001.parquet")

            excl_path = root / "exclude.jsonl"
            excl_path.write_text(json.dumps({"code": excluded_code}) + "\n", encoding="utf-8")

            old_argv = sys.argv
            try:
                sys.argv = [
                    "prepare_droidcollection.py",
                    "--local-parquet-dir", str(raw_dir),
                    "--output-dir", str(out_dir),
                    "--val-ratio", "0.15",
                    "--test-ratio", "0.15",
                    "--exclude-jsonl", str(excl_path),
                    "--test-jsonl-samples", "5",
                ]
                rc = pdc.main()
            finally:
                sys.argv = old_argv

            self.assertEqual(rc, 0)
            summary = json.loads((out_dir / "dataset_summary.json").read_text(encoding="utf-8"))
            # 42 input rows: 1 duplicate dropped, 1 external excluded -> 40 kept
            self.assertEqual(summary["total_kept_rows"], 40)
            self.assertEqual(summary["excluded_external_rows"], 1)
            self.assertEqual(summary["dedup_dropped_rows"], 1)

            # Verify zero overlap between train/val/test and binary label mapping
            split_hashes: dict[str, set[str]] = {}
            for sp in ("train", "val", "test"):
                stbl = pq.read_table(out_dir / f"{sp}.parquet")
                sp_codes = stbl.column("code").to_pylist()
                sp_labels = stbl.column("label").to_pylist()
                sp_raw = stbl.column("raw_label").to_pylist()
                split_hashes[sp] = set(sp_codes)
                for lbl, rl in zip(sp_labels, sp_raw):
                    if rl == "HUMAN_GENERATED":
                        self.assertEqual(lbl, 0)
                    else:
                        self.assertEqual(lbl, 1)
            self.assertFalse(split_hashes["train"] & split_hashes["val"])
            self.assertFalse(split_hashes["train"] & split_hashes["test"])
            self.assertFalse(split_hashes["val"] & split_hashes["test"])
            self.assertTrue((out_dir / "test_eval_sample.jsonl").is_file())

    def test_export_engine_roundtrip_and_temperature_calibration(self) -> None:
        import torch
        from tokenizers import Tokenizer
        from tokenizers.models import WordLevel
        from tokenizers.pre_tokenizers import Whitespace
        from tokenizers.processors import TemplateProcessing
        from transformers import BertConfig, BertModel, PreTrainedTokenizerFast

        import download_models
        from engine import Engine
        from settings import Settings
        from train_modernbert import ModernBertBinaryClassifier, export_dropin_model

        # Construct a tiny fast offline encoder + tokenizer matching ModernBERT's [CLS] ... [SEP] contract
        vocab = {"[PAD]": 0, "[UNK]": 1, "[CLS]": 2, "[SEP]": 3, "x": 4, "def": 5, "foo": 6, "return": 7, "1": 8}
        tok_backend = Tokenizer(WordLevel(vocab=vocab, unk_token="[UNK]"))
        tok_backend.pre_tokenizer = Whitespace()
        tok_backend.post_processor = TemplateProcessing(
            single="[CLS] $A [SEP]",
            special_tokens=[("[CLS]", 2), ("[SEP]", 3)],
        )
        tokenizer = PreTrainedTokenizerFast(
            tokenizer_object=tok_backend,
            cls_token="[CLS]",
            sep_token="[SEP]",
            pad_token="[PAD]",
            unk_token="[UNK]",
        )
        cfg = BertConfig(
            vocab_size=len(vocab),
            hidden_size=32,
            num_hidden_layers=1,
            num_attention_heads=2,
            intermediate_size=64,
            max_position_embeddings=512,
        )
        encoder = BertModel(cfg)
        model = ModernBertBinaryClassifier(encoder, hidden_size=32, projection_dim=16).eval()

        with tempfile.TemporaryDirectory() as tmp:
            export_dir = Path(tmp) / "exported_model"
            temp_val = 2.5
            ckpt_rev = export_dropin_model(
                model=model,
                is_lora=False,
                tokenizer=tokenizer,
                export_dir=export_dir,
                calibration={"temperature": temp_val},
                metadata={"finetune_mode": "full"},
                encoder_repo="answerdotai/ModernBERT-large",
                encoder_revision="test-enc-rev",
            )
            self.assertTrue(ckpt_rev.startswith("modernbert-binary-"))
            readme_text = (export_dir / "droiddetect" / "README.md").read_text(encoding="utf-8")
            self.assertIn("ModernBERT-large", readme_text)

            # Verify download_models.py preserves this locally fine-tuned model without hitting network
            settings = Settings(
                provider="droiddetect",
                token="test",
                cpu_threads=1,
                max_code_bytes=100000,
                device="cpu",
                model_dir=export_dir,
            )
            download_models.download(settings)

            # Verify Engine loads both calibrated and uncalibrated modes accurately
            eng_raw = Engine(settings, apply_calibration=False)
            eng_cal = Engine(settings, apply_calibration=True)
            self.assertEqual(eng_cal.checkpoint_revision, ckpt_rev)
            self.assertEqual(eng_cal.encoder_repo, "answerdotai/ModernBERT-large")
            self.assertAlmostEqual(eng_cal.temperature, temp_val, places=6)
            info = eng_cal.runtime_info()
            self.assertTrue(info["calibrationApplied"])
            self.assertEqual(info["encoderRepo"], "answerdotai/ModernBERT-large")
            self.assertEqual(info["hiddenSize"], 32)

            code = "def foo return 1"
            res_raw = eng_raw.detect(code, "python")
            res_cal = eng_cal.detect(code, "python")
            self.assertEqual(res_cal["encoderRepo"], "answerdotai/ModernBERT-large")
            self.assertAlmostEqual(res_cal["temperature"], temp_val, places=6)
            self.assertTrue(res_cal["calibrationApplied"])
            self.assertFalse(res_raw["calibrationApplied"])

            # Verify exact logit/T equivalence
            ids = tokenizer(code, return_tensors="pt", return_token_type_ids=False)
            with torch.inference_mode():
                logits = model(ids["input_ids"], ids["attention_mask"])
                expected_raw = torch.softmax(logits, dim=-1)[0, 1].item()
                expected_cal = torch.softmax(logits / temp_val, dim=-1)[0, 1].item()
            self.assertAlmostEqual(res_raw["aiScore"], expected_raw, places=6)
            self.assertAlmostEqual(res_cal["aiScore"], expected_cal, places=6)


if __name__ == "__main__":
    unittest.main()
