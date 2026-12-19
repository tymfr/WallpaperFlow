"""Convert Intel facial-landmarks-35-adas-0002 FP32 IR (Apache 2.0) to ONNX.
Usage: python tools/models/contour.py checks/1.8.0/face
The two input files are checked against the Open Model Zoo manifest.
"""
import hashlib
from pathlib import Path
import sys
import xml.etree.ElementTree as ET

import numpy as np
from onnx import TensorProto, checker, helper as h, numpy_helper as nh

def checked(ext, expected):
    data = Path(sys.argv[1] + ext).read_bytes()
    if hashlib.sha384(data).hexdigest() != expected:
        raise ValueError("Unexpected Open Model Zoo input")
    return data

xml = ET.fromstring(checked(".xml", "8f004da1bd7cc8124dbaab6d5514402bd48067b4a4f6e63bb1a37c607fbb0e7af2da5e215563e6f6f652795c105cf9c2"))
raw = checked(".bin", "22a134ab9f84ab362a725696def1f26e4fc8bf47d3333a9717f6678a32779b5d1996f74abfddf98637c0a67bb1dc008d")
nodes, init, edges = [], [], {}
for e in xml.findall("edges/edge"):
    edges.setdefault(e.get("to-layer"), {})[int(e.get("to-port"))] = "l" + e.get("from-layer")

for l in xml.findall("layers/layer"):
    k, op, d = l.get("id"), l.get("type"), l.find("data")
    out = "l" + k
    ins = [x for _, x in sorted(edges.get(k, {}).items())]
    attrs = {}
    if op == "Parameter":
        nodes.append(h.make_node("Identity", ["data"], [out]))
        continue
    if op == "Result":
        nodes.append(h.make_node("Identity", ins, ["align_fc3"]))
        continue
    if op == "Const":
        offset, size = int(d.get("offset")), int(d.get("size"))
        dtype = {"i64": "<i8", "f32": "<f4", "i32": "<i4"}[d.get("element_type")]
        a = np.frombuffer(raw[offset:offset+size], dtype).reshape(tuple(map(int, d.get("shape").split(","))))
        if a.dtype.kind == "i":
            a = a.astype(np.int64)
        if a.size >= 1024 and a.dtype == np.float32:
            init.append(nh.from_array(a.astype(np.float16), out + "_half"))
            nodes.append(h.make_node("Cast", [out + "_half"], [out], to=TensorProto.FLOAT))
        else:
            init.append(nh.from_array(a, out))
        continue
    if op == "Convolution":
        def ints(key):
            return list(map(int, d.get(key).split(",")))
        attrs.update(strides=ints("strides"), dilations=ints("dilations"), pads=ints("pads_begin")+ints("pads_end"))
    if op in ("Concat", "SoftMax"):
        attrs["axis"] = int(d.get("axis"))
    op = {"Convolution":"Conv", "ReLU":"Relu", "SoftMax":"Softmax", "Multiply":"Mul", "Subtract":"Sub"}.get(op, op)
    nodes.append(h.make_node(op, ins, [out], **attrs))

info = h.make_tensor_value_info
g = h.make_graph(nodes, "Intel-35", [info("data", 1, [1,3,60,60])], [info("align_fc3", 1, [1,70])], init)
model = h.make_model(g, opset_imports=[h.make_opsetid("", 13)], ir_version=7)
checker.check_model(model, full_check=True)
Path("internal/art/contour.bin").write_bytes(model.SerializeToString())
