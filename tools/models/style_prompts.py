"""Generate a small bank of public CLIP text embeddings. No photos or user data.
Run from the source root with the Xenova CLIP ViT-B/32 tokenizer and text
model in the directory passed on the command line.
"""
import hashlib
import json
from pathlib import Path
import re
import sys

import numpy as np
import onnxruntime as ort

root = Path(sys.argv[1])


def pinned(name, digest):
    data = (root / name).read_bytes()
    if hashlib.sha256(data).hexdigest() != digest:
        raise ValueError(name)
    return data


tokenizer = json.loads(pinned("tokenizer.json", "f7f3b7af117d467b58374797691a6438d3e6b9e9cef800dfd5dced7f697a90cd"))["model"]
ranks = {tuple(k.split()): i for i, k in enumerate(tokenizer["merges"])}
vocab = tokenizer["vocab"]


def encode(sentence):
    # Only lower-case ASCII words occur in this prompt set.
    tokens = [49406]
    for word in re.findall("[a-z]+", sentence):
        bpe = list(word)
        bpe[-1] += "</w>"
        while len(bpe) > 1:
            pairs = list(zip(bpe, bpe[1:]))
            pair = min(pairs, key=lambda p: ranks.get(p, 1 << 30))
            if pair not in ranks:
                break
            i = 0
            merged = []
            while i < len(bpe):
                if tuple(bpe[i:i + 2]) == pair:
                    merged.append("".join(pair))
                    i += 2
                else:
                    merged.append(bpe[i])
                    i += 1
            bpe = merged
        tokens.extend(vocab[x] for x in bpe)
    return tokens + [49407]


groups = {
    "妆容": {"自然妆": "with natural minimal makeup", "精致妆": "with glamorous makeup and lipstick",
           "淡妆": "with soft pastel makeup", "": "with a face too distant to see"},
    "发型": {"长发": "with long flowing hair", "短发": "with short hair", "盘发": "with hair in a bun",
           "披发": "with hair loose over the shoulders", "马尾": "with a ponytail", "": "with hair hidden"},
    "服饰": {"汉服": "wearing traditional chinese hanfu robes", "旗袍": "wearing a qipao cheongsam",
           "时装": "wearing designer fashion", "休闲装": "wearing casual clothes", "西装": "wearing a suit",
           "礼服": "wearing an evening gown", "": "in ordinary clothing"},
    "画面氛围": {"古典": "in an elegant classical setting", "清新": "in a bright fresh airy setting",
              "温柔": "in soft warm light", "冷淡": "in a cool minimalist setting",
              "文艺": "in an artistic poetic atmosphere", "": "against a plain background"},
    "摄影风格": {"电影感": "in cinematic dramatic lighting", "环境人像": "in an expansive scenic background",
              "特写": "in an extreme facial closeup", "写真": "in a studio fashion photoshoot",
              "": "in a candid everyday photograph"},
}
opts = ort.SessionOptions()
opts.intra_op_num_threads = 1
session = ort.InferenceSession(pinned("text_model_quantized.onnx",
    "73baab855d406190da9faa498cfedf65f15cf309f4cc7385b7b032e6d08e5c3a"), opts,
    providers=["CPUExecutionProvider"])
out = bytearray()
for group, choices in groups.items():
    for label, detail in choices.items():
        rows = []
        for prefix in ("a portrait of a person ", "a photograph of a woman ", "a photo of someone "):
            ids = np.array([encode(prefix + detail)], dtype=np.int64)
            vector = session.run(["text_embeds"], {"input_ids": ids})[0][0]
            rows.append(vector / np.linalg.norm(vector))
        v = np.mean(rows, axis=0)
        out.extend((group + "|" + label + "|").encode())
        out.extend(np.rint(v * (127 / np.max(abs(v)))).astype("int8").tobytes())
Path("internal/art/style.bin").write_bytes(out)
print(hashlib.sha256(out).hexdigest())
