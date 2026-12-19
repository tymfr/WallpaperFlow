"""Compare both ONNX encoders against their FP32 control graphs, one thread."""
import argparse
from pathlib import Path
import numpy as np
import onnxruntime as ort
from PIL import Image

p = argparse.ArgumentParser()
p.add_argument("kit", type=Path)
p.add_argument("reference", type=Path)
opts = p.parse_args()
pictures = sorted(Path("internal/art/welcome").glob("*.jpg"))
words = ["星空下月光照耀的蓝色湖面上一艘小帆船", "黄昏落日紫色的山川湖泊", "森林", "日出", "海滩", "沙漠", "雪山", "一只小狗"]
vocab = {w: i for i, w in enumerate((opts.kit / "vocab.txt").read_text(encoding="utf8").splitlines())}
session = ort.SessionOptions()
session.intra_op_num_threads = session.inter_op_num_threads = 1
session.enable_cpu_mem_arena = False


def tokens(query):
    ids = [vocab["[CLS]"]] + [vocab.get(x, vocab["[UNK]"]) for x in query][:50] + [vocab["[SEP]"]]
    return np.array(ids + [0]*(52-len(ids)), "int64")


def predict(folder, name, data):
    model = ort.InferenceSession(str(folder / (name + ".onnx")), session, providers=["CPUExecutionProvider"])
    key = model.get_inputs()[0].name
    return np.vstack([model.run(None, {key: row})[0] for row in data])


def evaluate(name, data):
    result = []
    for folder in [opts.reference, opts.kit]:
        vec = predict(folder, name, data)
        result.append(vec/np.linalg.norm(vec, axis=1, keepdims=True))
    agreement = (result[0]*result[1]).sum(axis=1)
    print(name, "min/avg cosine to FP32:", agreement.min(), agreement.mean())
    if not np.all(agreement > .98):
        raise ValueError("Unexpected embedding divergence.")
    return result[1]


def pixels(path):
    with Image.open(path) as f:
        return np.array(f.convert("RGB").resize((224,224), Image.Resampling.BICUBIC)).transpose(2,0,1)[None] / 255


rgb = [pixels(path) for path in pictures]
mean = np.array([.48145466,.4578275,.40821073]).reshape(3, 1, 1)
std = np.array([.26862954,.26130258,.27577711]).reshape(3, 1, 1)
images = evaluate("rn50-image", [((x-mean)/std).astype("float32") for x in rgb])
text = evaluate("rbt3-text", [tokens(q) for q in words])
print("Semantic similarities: queries x artwork\n", (text@images.T).round(3))
scores = predict(opts.kit, "nima-technical", [(x*2-1).astype("float32") for x in rgb])@np.arange(10)*100/9
print("NIMA technical scores:", scores.round(2))
