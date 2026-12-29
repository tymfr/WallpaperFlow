"""Convert Google MediaPipe Selfie Multiclass v1 to ONNX for the system runtime.
Source: https://storage.googleapis.com/mediapipe-models/image_segmenter/selfie_multiclass_256x256/float32/1/selfie_multiclass_256x256.tflite
Apache-2.0. Requires numpy 1.26.4, onnx 1.17.0, tflite 2.18.0.
Only accepts the pinned original; emits NHWC logits, with RGB input in [-1,1].
"""
from pathlib import Path
import sys, hashlib
import numpy as np
import tflite as t
import onnx
from onnx import helper as h, numpy_helper as nh

raw = Path(sys.argv[1]).read_bytes()
assert hashlib.sha256(raw).hexdigest() == "c6748b1253a99067ef71f7e26ca71096cd449baefa8f101900ea23016507e0e0"
model = t.Model.GetRootAsModel(raw, 0)
g = model.Subgraphs(0)
nodes, weights = [], {}
names = {0:"image", 372:"logits"}

def value(i):
    a = g.Tensors(int(i))
    return np.frombuffer(model.Buffers(a.Buffer()).DataAsNumpy(),
                         np.float32 if a.Type()==0 else np.int32).reshape(a.ShapeAsNumpy())

def const(key, a):
    weights[key] = nh.from_array(np.asarray(a), key)
    return key

def name(i):
    if 0 < i < 198:
        return const("c%d"%i, value(i))
    return names.get(i,"v%d"%i)

def node(kind, ins, out, **kw):
    nodes.append(h.make_node(kind, ins, [out], **kw))
    return out

def opt(cls):
    obj = cls()
    obj.Init(op.BuiltinOptions().Bytes, op.BuiltinOptions().Pos)
    return obj

for n in range(g.OperatorsLength()):
    op = g.Operators(n)
    k = model.OperatorCodes(op.OpcodeIndex()).BuiltinCode()
    a = op.InputsAsNumpy()
    y = op.Outputs(0)
    final = name(y)
    activation = 0
    if k in (3,4,67,0,18):
        o = opt({3:t.Conv2DOptions,4:t.DepthwiseConv2DOptions,67:t.TransposeConvOptions,
                 0:t.AddOptions,18:t.MulOptions}[k])
        activation = o.FusedActivationFunction()
    out = final+"_pre" if activation else final
    if k in (3,4,67):
        x = node("Transpose",[name(a[2 if k==67 else 0])],out+"_in",perm=[0,3,1,2])
        filt = value(a[1]).transpose((3,0,1,2) if k in (4,67) else (0,3,1,2))
        inp = [x,const(out+"_w",filt),name(a[3 if k==67 else 2])]
        c = node("ConvTranspose" if k==67 else "Conv",inp,out+"_conv",
                 group=int(filt.shape[0]) if k==4 else 1,
                 strides=[o.StrideH(),o.StrideW()],auto_pad="VALID" if o.Padding() else "SAME_UPPER")
        node("Transpose",[c],out,perm=[0,2,3,1])
    elif k in (0,18):
        node("Add" if k==0 else "Mul",list(map(name,a)),out)
    elif k==22:
        node("Reshape",[name(a[0]),const(out+"_shape",g.Tensors(y).ShapeAsNumpy().astype(np.int64))],out)
    elif k==39:
        node("Transpose",[name(a[0])],out,perm=value(a[1]).tolist())
    elif k==25:
        assert opt(t.SoftmaxOptions).Beta()==1
        node("Softmax",[name(a[0])],out,axis=-1)
    elif k==74:
        node("ReduceSum",[name(a[0]),const(out+"_axes",value(a[1]).astype(np.int64))],out,keepdims=1)
    elif k in (23,97):
        o = opt(t.ResizeBilinearOptions if k==23 else t.ResizeNearestNeighborOptions)
        mode = "align_corners" if o.AlignCorners() else "half_pixel" if o.HalfPixelCenters() else "asymmetric"
        x = node("Transpose",[name(a[0])],out+"_in",perm=[0,3,1,2])
        shape = g.Tensors(y).ShapeAsNumpy()[[0,3,1,2]].astype(np.int64)
        c = node("Resize",[x,"","",const(out+"_size",shape)],out+"_resize",
                 mode="linear" if k==23 else "nearest",coordinate_transformation_mode=mode,
                 nearest_mode="round_prefer_ceil" if o.HalfPixelCenters() else "floor")
        node("Transpose",[c],out,perm=[0,2,3,1])
    else:
        raise ValueError(k)
    if activation==1:
        node("Relu",[out],final)
    elif activation==3:
        node("Clip",[out,const("zero",np.float32(0)),const("six",np.float32(6))],final)
    else:
        assert not activation, activation

def tensor(key,c):
    return h.make_tensor_value_info(key,1,[1,256,256,c])

graph=h.make_graph(nodes,"selfie_multiclass",[tensor("image",3)],[tensor("logits",6)],list(weights.values()))
result=h.make_model(graph,ir_version=8,opset_imports=[h.make_opsetid("",13)])
onnx.checker.check_model(result,full_check=True)
onnx.save(result,Path(__file__).resolve().parents[2]/"internal/art/skin.bin")
