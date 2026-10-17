from __future__ import annotations

import importlib
import json
import platform
import sys

modules = {}
for name in ("torch", "transformers", "safetensors", "tokenizers", "numpy"):
    try:
        module = importlib.import_module(name)
        modules[name] = {"available": True, "version": getattr(module, "__version__", "unknown")}
    except Exception as exc:
        modules[name] = {"available": False, "error": f"{type(exc).__name__}: {exc}"}

print(json.dumps({
    "python": sys.version,
    "executable": sys.executable,
    "platform": platform.platform(),
    "modules": modules,
}, indent=2))
