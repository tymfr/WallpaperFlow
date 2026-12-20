# 拾景可选模型包

解压后，在 AI 工作台的模型管理中选择要导入的组件，指定包含 ONNX 文件的文件夹。NIMA 技术质量评分使用 `nima-technical.onnx`。中文检索使用 `rn50-image.onnx`、`rbt3-text.onnx` 和 `vocab.txt`。拾景按文件大小和 SHA-256 验证，分析和搜索在本地进行。

NIMA 输出 10 个质量等级的概率，拾景将期望值从 1 至 10 映射到 0 至 100。结果用于辅助排序。中文图文检索使用同一模型的图像和文本编码器。最多解析 50 个正文词元。中文模型共约 78.77 MB，NIMA 约 12.96 MB。推理峰值内存包含解码缓存和浮点张量，会高于下载体积。

## 来源与变更

- [idealo Image Quality Assessment](https://github.com/idealo/image-quality-assessment) 提供 [MobileNet 技术评分权重](https://github.com/idealo/image-quality-assessment/blob/master/models/MobileNet/weights_mobilenet_technical_0.11.hdf5)。Copyright 2018 idealo internet GmbH. All rights reserved. 上游项目采用 Apache License 2.0，见 LICENSE-idealo.txt。拾景将 Keras 2.1.6 的网络和原始参数转换为 NCHW、单图、FP32 ONNX，并保留对称补边。
- [OFA-Sys Chinese-CLIP RN50](https://huggingface.co/OFA-Sys/chinese-clip-rn50) 的模型卡标明 Apache License 2.0，见 LICENSE-Apache-2.0.txt。使用 [ModelScope 同名权重](https://modelscope.cn/models/AI-ModelScope/chinese-clip-rn50) 中的 `clip_cn_rn50.pt`。拾景将原始检查点拆分为 RN50 图像图和 RBT3 文本图，将大部分权重按通道量化成 INT8，保留视觉网络前段及部分小参数的浮点精度。词嵌入仅在查表后解量化。模型未经再次训练。
- [Chinese-CLIP 项目](https://github.com/OFA-Sys/Chinese-CLIP) 提供[分词词表](https://github.com/OFA-Sys/Chinese-CLIP/blob/master/cn_clip/clip/vocab.txt)及参考实现。词表原样分发。上游代码仓库提供 MIT 许可，版权及许可声明见 LICENSE-Chinese-CLIP.txt。

## 开发复核

用户端无需安装 Python。构建工具位于源代码的 tools/models。将 SHA-256 匹配的上述三个输入命名为 `technical.hdf5`、`clip_cn_rn50.pt`、`vocab.txt`，放在单独的临时目录。导出脚本会在解析前校验三个输入。使用 Python 3.12、NumPy 2.3.5、onnx 1.17.0、h5py 3.12.1、protobuf 5.29.5。对照测试另需 onnxruntime 1.22.1 和 Pillow 13.0.0。在项目根目录执行以下命令，将 `input` 换成来源目录。

```powershell
python tools/models/export.py input checks/model-kit
python tools/models/export.py input checks/reference --reference
python tools/models/verify.py checks/model-kit checks/reference
$env:WF_AI_KIT_TEST = (Resolve-Path checks/model-kit).Path
go test -count=1 -v -run '^TestAIKit' ./internal/desktop
```

核对记录位于 checks/1.0.0/models。6 张内置插画和 8 条中文查询的对照结果中，FP32 图像和文本特征与官方 PyTorch 实现的余弦相似度均为 1.00000（保留五位小数）。发布包与 FP32 参考的最小余弦相似度分别为 0.99671 和 0.99924。此项衡量模型转换误差。实际检索顺序仍受图片风格、主体、描述用词和标签影响。NIMA 已通过系统 ONNX Runtime 真实推理测试，未与原始 Keras 运行环境进行逐值对照。

## 478 点模型

从 [官方 Face Landmarker float16 v1](https://storage.googleapis.com/mediapipe-models/face_landmarker/face_landmarker/float16/1/face_landmarker.task) 获取 face_landmarker.task，保存在被忽略的 checks 目录。运行 `python tools/models/mesh.py checks/face_landmarker.task --verify`。输入 SHA-256 固定为 `64184e229b263107bc2b804c6625db1341ff2bb731874b0bcc2fe6544e0bc9ff`。转换使用 tflite 2.18.0、onnx 1.17.0 和 numpy。校验还需要 ai-edge-litert 2.5.0 和 onnxruntime。比较原始 TFLite 和转换后 ONNX 的两个输出，固定随机输入，不需要任何图片。只将校验后的 internal/art/mesh.bin 加入公开资源清单。应用运行不依赖 Python。
