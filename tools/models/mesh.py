"""Extract the landmark and presence heads from Google's Face Landmarker v1.

python tools/models/mesh.py path/to/face_landmarker.task [--verify]
Dependencies: tflite 2.18.0, onnx 1.17.0, numpy. Optional verification uses
ai-edge-litert + onnxruntime. No network access or photos are required here.
"""
import hashlib
import sys
from pathlib import Path
import zipfile

import numpy as np
from onnx import checker, helper as h, numpy_helper as nh
import tflite as t

# https://storage.googleapis.com/mediapipe-models/face_landmarker/face_landmarker/float16/1/face_landmarker.task
task = Path(sys.argv[1])
if hashlib.sha256(task.read_bytes()).hexdigest() != "64184e229b263107bc2b804c6625db1341ff2bb731874b0bcc2fe6544e0bc9ff":
    raise ValueError("Expected Face Landmarker float16 version 1")
with zipfile.ZipFile(task) as archive:
    buf = archive.read("face_landmarks_detector.tflite")
model = t.Model.GetRootAsModel(buf, 0)
g = model.Subgraphs(0)
codes = {v: k for k, v in vars(t.BuiltinOperator).items() if isinstance(v, int)}
nodes, constants, params = [], [], {}
names = {0: "image", 473: "landmarks", 472: "presence"}


def literal(idx, dtype):
    tensor = g.Tensors(idx)
    data = model.Buffers(tensor.Buffer()).DataAsNumpy()
    return np.frombuffer(data, dtype).reshape(tensor.ShapeAsNumpy())


def attr(op, cls):
    raw = op.BuiltinOptions()
    opts = cls()
    opts.Init(raw.Bytes, raw.Pos)
    if opts.FusedActivationFunction():
        raise ValueError("Unsupported activation")
    return opts


def weight(key, value):
    if key not in params:
        params[key] = True
        constants.append(nh.from_array(value, key + "_fp16"))
        nodes.append(h.make_node("Cast", [key + "_fp16"], [key], to=1))
    return key


def ref(i):
    return names.get(i, "v" + str(i))


# Keep spatial tensors in NCHW. FP16 constants are expanded to FP32 by ORT.
weights = {}
for i in range(g.OperatorsLength()):
    op = g.Operators(i)
    name = codes[model.OperatorCodes(op.OpcodeIndex()).BuiltinCode()]
    ins, out = op.InputsAsNumpy(), op.Outputs(0)
    if name == "DEQUANTIZE":
        weights[out] = literal(ins[0], "<f2")
        continue
    if out in (471, 474, 475):  # tongue classifier is unused
        continue
    x = [ref(ins[0])]
    args = {}
    if name in ("CONV_2D", "DEPTHWISE_CONV_2D", "MAX_POOL_2D"):
        opts = attr(op, {"CONV_2D": t.Conv2DOptions, "DEPTHWISE_CONV_2D": t.DepthwiseConv2DOptions,
                         "MAX_POOL_2D": t.Pool2DOptions}[name])
        args["strides"] = [opts.StrideH(), opts.StrideW()]
        args["auto_pad"] = "SAME_UPPER" if opts.Padding() == t.Padding.SAME else "VALID"
        if name == "MAX_POOL_2D":
            kind = "MaxPool"
            args["kernel_shape"] = [opts.FilterHeight(), opts.FilterWidth()]
        else:
            kind = "Conv"
            kernel = weights[ins[1]]
            args["dilations"] = [opts.DilationHFactor(), opts.DilationWFactor()]
            if name == "DEPTHWISE_CONV_2D":
                kernel = kernel.transpose(3, 0, 1, 2)
                args["group"] = int(kernel.shape[0])
            else:
                kernel = kernel.transpose(0, 3, 1, 2)
            x.extend([weight(ref(ins[1]), kernel), weight(ref(ins[2]), weights[ins[2]])])
    elif name == "PRELU":
        kind = "PRelu"
        x.append(weight(ref(ins[1]), weights[ins[1]].reshape(-1, 1, 1)))
    elif name == "ADD":
        kind = "Add"
        x.append(ref(ins[1]))
    elif name == "PAD":
        kind = "Pad"
        pad = literal(ins[1], "<i4")[[0, 3, 1, 2]].T.flatten().astype(np.int64)
        key = ref(out) + "_pad"
        constants.append(nh.from_array(pad, key))
        x.append(key)
    else:
        raise ValueError(name)
    nodes.append(h.make_node(kind, x, [ref(out)], **args))

info = h.make_tensor_value_info
graph = h.make_graph(nodes, "MediaPipeFaceMeshV2", [info("image", 1, [1, 3, 256, 256])],
                     [info("landmarks", 1, [1, 1434, 1, 1]), info("presence", 1, [1, 1, 1, 1])],
                     constants)
result = h.make_model(graph, opset_imports=[h.make_opsetid("", 13)], ir_version=7)
checker.check_model(result, full_check=True)
encoded = result.SerializeToString()
if "--verify" in sys.argv:
    from ai_edge_litert.interpreter import Interpreter
    import onnxruntime as ort

    src = Interpreter(model_content=buf, num_threads=1)
    src.allocate_tensors()
    settings = ort.SessionOptions()
    settings.intra_op_num_threads = 1
    dst = ort.InferenceSession(encoded, settings, providers=["CPUExecutionProvider"])
    rng = np.random.default_rng(17)
    for _ in range(3):
        image = rng.random((1, 256, 256, 3), dtype=np.float32)
        src.set_tensor(0, image)
        src.invoke()
        outputs = dst.run(None, {"image": image.transpose(0, 3, 1, 2)})
        for tensor, output in zip((473, 472), outputs):
            expected = src.get_tensor(tensor).flatten()
            np.testing.assert_allclose(output.flatten(), expected, rtol=1e-4, atol=2e-3)
            print(tensor, np.max(np.abs(expected - output.flatten())))
Path("internal/art/mesh.bin").write_bytes(encoded)
print(hashlib.sha256(encoded).hexdigest())
