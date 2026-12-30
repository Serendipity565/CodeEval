"""Pinned local ModernBERT-large binary detector metadata; no student code leaves the host."""

ENCODER_REPO = "answerdotai/ModernBERT-large"
ENCODER_REVISION = "45bb4654a4d5aaff24dd11d4781fa46d39bf8c13"
CHECKPOINT_REPO = "local-modernbert-binary"
CHECKPOINT_REVISION = "modernbert-binary-20261230-31e1f6b9a20c"
CHECKPOINT_FILES = ("config.json", "pytorch_model.bin", "tokenizer.json",
                    "tokenizer_config.json", "special_tokens_map.json", "README.md")
SUPPORTED_LANGUAGES = ("python", "java", "cpp", "go")
VERSION = "droiddetect-binary-chunks-v1"
PREPROCESSING_VERSION = "raw-source-v1"


def normalize_language(language):
    language = language.strip().lower()
    return "cpp" if language in ("c++", "cxx") else language
