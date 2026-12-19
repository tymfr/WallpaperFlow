"""Reproducible stand-alone CPU graph exporter for the optional AI model kit.

Does not import PyTorch/TensorFlow or execute model code. Only accepts the
three audited inputs listed in README.md. Run once during release preparation.
"""
import argparse
import io
import pickle
from collections import OrderedDict
from hashlib import sha256
from pathlib import Path
from zipfile import ZipFile

import h5py
import numpy as np
import onnx
from onnx import TensorProto, helper as H, numpy_helper as NH


def digest(path):
    h = sha256()
    with path.open("rb") as f:
        for block in iter(lambda: f.read(1 << 20), b""):
            h.update(block)
    return h.hexdigest()


def checked(path, expected):
    if digest(path) != expected:
        raise ValueError(f"Wrong checksum: {path}")
    return path


def tensor(data, offset, shape, stride, *_):
    result = data[offset:offset + int(np.prod(shape))].reshape(shape)
    if tuple(s // data.itemsize for s in result.strides) != stride:
        raise ValueError("unexpected noncontiguous tensor")
    return result


class Reader(pickle.Unpickler):
    """Read this specific tensor archive. No module lookup or code import."""

    def find_class(self, module, name):
        return {
            ("torch", "FloatStorage"): np.float32,
            ("torch", "LongStorage"): np.int64,
            ("torch._utils", "_rebuild_tensor_v2"): tensor,
            ("collections", "OrderedDict"): OrderedDict,
        }[(module, name)]

    def persistent_load(self, pid):
        typ, dtype, key, _, size = pid
        if typ != "storage":
            raise ValueError(typ)
        return np.frombuffer(self.archive.read("archive/data/" + key), dtype=dtype, count=size)


def read_weights(path):
    with ZipFile(path) as archive:
        reader = Reader(io.BytesIO(archive.read("archive/data.pkl")))
        reader.archive = archive
        weights = reader.load()["state_dict"]
        return {key.removeprefix("module."): value for key, value in weights.items()}


class Graph:
    def __init__(self, output, name, quantized):
        self.output, self.name, self.quantized = output, name, quantized
        self.weights, self.nodes = [], []

    def constant(self, value):
        key = "k" + str(len(self.weights))
        self.weights.append(NH.from_array(np.asarray(value), key))
        return key

    def node(self, op, *args, **attrs):
        key = "v" + str(len(self.nodes))
        inputs = [arg if isinstance(arg, str) else self.constant(arg) for arg in args]
        self.nodes.append(H.make_node(op, inputs, [key], **attrs))
        return key

    def weight(self, w, axis=0):
        if not self.quantized:
            return self.constant(w)
        # Per-output signed weights. No activation calibration. Transient
        # buffers and the working set at inference still include FP32 data.
        dims = tuple(d for d in range(w.ndim) if d != axis)
        scale = np.maximum(np.max(np.abs(w), axis=dims, keepdims=True) / 127, 1e-12)
        q = np.rint(w / scale).clip(-127, 127).astype("int8")
        return self.node("DequantizeLinear", q, scale.ravel(),
                         np.zeros(w.shape[axis], dtype="int8"), axis=axis)

    def save(self, out, size, text=False, ratings=False):
        name = "ratings" if ratings else "embedding"
        self.nodes[-1].output[0] = name
        assert out == "v" + str(len(self.nodes)-1)
        inp = H.make_tensor_value_info("tokens", TensorProto.INT64, [52]) if text else \
            H.make_tensor_value_info("pixels", TensorProto.FLOAT, [1, 3, 224, 224])
        result = H.make_tensor_value_info(name, TensorProto.FLOAT, [1, size])
        graph = H.make_graph(self.nodes, self.name, [inp], [result], self.weights)
        model = H.make_model(graph, opset_imports=[H.make_opsetid("", 13)], ir_version=8)
        onnx.checker.check_model(model)
        path = self.output / (self.name + ".onnx")
        path.write_bytes(model.SerializeToString(deterministic=True))
        print(path.name, path.stat().st_size, digest(path), flush=True)


def nima(output, file):
    # idealo used Keras 2.1.6. Its MobileNet applies symmetric zero padding
    # before all 3x3 convolutions, including stride-2 layers.
    graph = Graph(output, "nima-technical", False)
    op = graph.node

    def layer(x, name, stride):
        dw = name.startswith("conv_dw")
        field = "depthwise_kernel" if dw else "kernel"
        w = file[f"{name}/{name}/{field}:0"][:]
        w = w.transpose((2, 3, 0, 1) if dw else (3, 2, 0, 1))
        x = op("Conv", x, w, pads=[w.shape[2]//2]*4, strides=[stride]*2,
               group=w.shape[0] if dw else 1)
        bn = file[f"{name}_bn/{name}_bn"]
        params = [bn[field + ":0"][:] for field in ("gamma", "beta", "moving_mean", "moving_variance")]
        x = op("BatchNormalization", x, *params, epsilon=0.001)
        return op("Clip", x, np.float32(0), np.float32(6))

    x = layer("pixels", "conv1", 2)
    for i in range(1, 14):
        x = layer(x, f"conv_dw_{i}", 2 if i in (2, 4, 6, 12) else 1)
        x = layer(x, f"conv_pw_{i}", 1)
    dense = file["dense_1/dense_1"]
    x = op("Gemm", op("Flatten", op("GlobalAveragePool", x)), dense["kernel:0"][:], dense["bias:0"][:])
    graph.save(op("Softmax", x, axis=1), 10, ratings=True)


def attention(g, weights, x, prefix, length, heads, mask=None):
    op = g.node

    def affine(x, name):
        key = prefix + name
        w, b = weights[key + ".weight"], weights[key + ".bias"]
        return op("Gemm", x, g.weight(w), b, transB=1)

    def split(name, perm):
        a = affine(x, name)
        return op("Transpose", op("Reshape", a, np.array([length, heads, 64], "int64")), perm=perm)

    image = mask is None
    q = split("q_proj" if image else "query", [1, 0, 2])
    k = split("k_proj" if image else "key", [1, 2, 0])
    v = split("v_proj" if image else "value", [1, 0, 2])
    a = op("Mul", op("MatMul", q, k), np.float32(0.125))
    if not image:
        a = op("Add", a, mask)
    ctx = op("MatMul", op("Softmax", a, axis=2), v)
    result = op("Flatten", op("Transpose", ctx, perm=[1, 0, 2]))
    if image:
        return affine(op("Gather", result, np.array([0], "int64"), axis=0), "c_proj")
    return result


def chinese_image(output, weights, quantized):
    g = Graph(output, "rn50-image", quantized)
    op = g.node

    def block(x, name, bn, stride=1, relu=True):
        w = weights["visual." + name + ".weight"]
        # The stem and stage 1 are sensitive to rounding. Keeping them at
        # full precision costs under 1 MB and improves image alignment.
        kernel = g.weight(w) if name.startswith(("layer2", "layer3", "layer4")) else g.constant(w)
        x = op("Conv", x, kernel, pads=[w.shape[2]//2]*4, strides=[stride]*2)
        params = [weights["visual." + bn + "." + attr]
                  for attr in ("weight", "bias", "running_mean", "running_var")]
        x = op("BatchNormalization", x, *params, epsilon=1e-5)
        return op("Relu", x) if relu else x

    def pool(x):
        return op("AveragePool", x, kernel_shape=[2, 2], strides=[2, 2])

    x = block("pixels", "conv1", "bn1", stride=2)
    x = pool(block(block(x, "conv2", "bn2"), "conv3", "bn3"))
    for stage, count in enumerate([3, 4, 6, 3], 1):
        for i in range(count):
            prefix = f"layer{stage}.{i}."
            skip = x
            x = block(x, prefix + "conv1", prefix + "bn1")
            x = block(x, prefix + "conv2", prefix + "bn2")
            if i == 0:
                if stage > 1:
                    x, skip = pool(x), pool(skip)
                skip = block(skip, prefix + "downsample.0", prefix + "downsample.1", relu=False)
            x = block(x, prefix + "conv3", prefix + "bn3", relu=False)
            x = op("Relu", op("Add", x, skip))

    x = op("Transpose", op("Flatten", x, axis=2), perm=[1, 0])
    x = op("Concat", op("ReduceMean", x, axes=[0], keepdims=1), x, axis=0)
    x = op("Add", x, weights["visual.attnpool.positional_embedding"])
    g.save(attention(g, weights, x, "visual.attnpool.", 50, 32), 1024)


def chinese_text(output, weights, quantized):
    g = Graph(output, "rbt3-text", quantized)
    op = g.node

    def norm(x, prefix):
        avg = op("ReduceMean", x, axes=[1], keepdims=1)
        centered = op("Sub", x, avg)
        variance = op("ReduceMean", op("Mul", centered, centered), axes=[1], keepdims=1)
        scaled = op("Div", centered, op("Sqrt", op("Add", variance, np.float32(1e-12))))
        return op("Add", op("Mul", scaled, weights[prefix+".weight"]), weights[prefix+".bias"])

    def dense(x, prefix):
        w = weights[prefix+".weight"]
        return op("Gemm", x, g.weight(w), weights[prefix+".bias"], transB=1)

    prefix = "bert.embeddings."
    positions = weights[prefix+"position_embeddings.weight"][:52]
    types = weights[prefix+"token_type_embeddings.weight"][0]
    words = weights[prefix+"word_embeddings.weight"]
    if quantized:
        # Lookup before decoding: materialize only the 52 requested rows,
        # never the entire 21,128 x 768 floating-point vocabulary.
        scale = np.maximum(np.max(np.abs(words), axis=1, keepdims=True) / 127, 1e-12)
        ids = np.rint(words / scale).clip(-127, 127).astype("int8")
        selected = op("Gather", ids, "tokens", axis=0)
        x = op("Mul", op("Cast", selected, to=TensorProto.FLOAT), op("Gather", scale, "tokens", axis=0))
    else:
        x = op("Gather", words, "tokens", axis=0)
    x = norm(op("Add", op("Add", x, positions), types), prefix+"LayerNorm")
    pad = op("Equal", "tokens", np.int64(0))
    mask = op("Mul", op("Cast", pad, to=TensorProto.FLOAT), np.float32(-10000))
    for i in range(3):
        p = f"bert.encoder.layer.{i}."
        ctx = attention(g, weights, x, p+"attention.self.", 52, 12, mask)
        ctx = dense(ctx, p+"attention.output.dense")
        x = norm(op("Add", ctx, x), p+"attention.output.LayerNorm")
        h = dense(x, p+"intermediate.dense")
        erf = op("Erf", op("Div", h, np.float32(2**0.5)))
        h = op("Mul", op("Mul", h, np.float32(0.5)), op("Add", np.float32(1), erf))
        x = norm(op("Add", dense(h, p+"output.dense"), x), p+"output.LayerNorm")
    cls = op("Gather", x, np.array([0], "int64"), axis=0)
    g.save(op("MatMul", cls, g.weight(weights["text_projection"], axis=1)), 1024, text=True)


def export():
    parser = argparse.ArgumentParser()
    parser.add_argument("source", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument("--reference", action="store_true", help="write unquantized control graphs for validation")
    opts = parser.parse_args()
    root, out = opts.source, opts.output
    out.mkdir(parents=True, exist_ok=True)
    if not opts.reference:
        with h5py.File(checked(root / "technical.hdf5",
                "78c8bb95098fd27695de4147465f4fd504d0ca5e11699a487534854b5aeb3036")) as file:
            nima(out, file)
    vocab = checked(root / "vocab.txt", "45bbac6b341c319adc98a532532882e91a9cefc0329aa57bac9ae761c27b291c")
    (out / "vocab.txt").write_bytes(vocab.read_bytes())
    params = read_weights(checked(root / "clip_cn_rn50.pt",
                 "b196ee3ee528b70be1158ab1aafb1d2f1c801ad2d9ffb3bae31b0d305f82fc88"))
    chinese_image(out, params, not opts.reference)
    chinese_text(out, params, not opts.reference)


if __name__ == "__main__":
    export()
