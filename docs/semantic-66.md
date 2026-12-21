# 拾景 6.6 · 用一句话和参考图找照片

从首页搜索栏进入「一句话找图」。搜索在本机完成，不向外部服务发送照片、关键词或图像向量。

## 从描述开始

输入「帮我找一些穿着青绿色汉服，站在树林里，光线柔和，背景虚化，适合做横屏壁纸的照片」，点底部「语义搜索」。横屏是严格条件。服饰、背景、光线等画面描述用于排序，结果需要自行复核。

- 「解析并预览」继续支持原来的规则搜索，可以保存随索引更新的动态相册。遇到规则无法完整表达的画面描述，程序会尝试本地图文检索。
- 「语义搜索」可直接按描述排名。预览上方显示严格条件。可以在规则栏补充 `width>=2560 height>=1440 quality>=90`，然后点「更新预览」。重写描述后会重新解析条件。
- 「按排名全屏浏览」从预览位置开始连续查看。普通检索最多返回 200 张。保存排名结果时会创建自定义相册，保留此次入选的照片清单。新照片入库后可重新搜索，另存为新相册。
- 点「停止检索」可以取消等待。更换页面或关闭窗口时，迟到的结果将被丢弃。

## 选用本机能力

| 搜索档位 | 检索依据 |
| --- | --- |
| 轻量 | 文件名、标签、图像属性、参考图的色块分布和明暗结构。检索时无需加载模型 |
| 标准 | 在轻量基础上，使用中文 CLIP 文本与画面向量检索，参考图可以使用已索引的 CLIP 视觉特征 |
| 专业 | 在标准基础上，结合技术质量、屏幕适配、构图及个人标签偏好重新排序。已建 NIMA 索引时，技术质量包含 NIMA 估计 |

点「管理模型」安装或导入所需组件。要启用中文图文检索，请安装中文语义组件，选择「自动 · 全部已装模型」并运行分析。检索档位仅影响当前搜索，不改变后台索引策略。未安装中文模型或尚无可用图文向量时，可继续使用标签与构图检索。无标签、无索引的照片可能找不到。状态行显示实际参与排序的向量数量。

## 以图搜图

1. 找到一张合适的照片，用左右按钮选中预览，点「用预览图找相似」。暂无预览时可以用当前壁纸。
2. 输入「更加温暖，横屏」，再点「语义搜索」。参考图相似性与文字一起影响排序，横屏作为严格条件。原图与同内容副本不参与结果。
3. 点「取消参考图」即可恢复文字检索。直接在描述中提到「这张照片」或「当前壁纸」时，默认使用所选屏幕的壁纸作为参考。

## 查找双屏搭配

输入「从我最近半年收藏的图片中，找出最适合双屏搭配的二十组」，点「双屏搭配」。程序从排名靠前的最多 400 张中按配色、亮度、主题与画质组合，最多展示 20 组，同一内容不会重复入选。左右按钮按组预览。保存时会收集组内照片，实际轮换仍遵循现有多屏策略，不锁定组内关系。

收藏时间从本版开始记录。旧版本缺少确切时间的收藏不会进入「近半年收藏」结果，可改用「收藏」检索全部收藏。入库日期、拍摄日期和收藏日期互相独立。

## English

Open **Ask library** from Home. **Interpret** supports editable smart-album rules. **Semantic search** ranks local photos using tags, optional Chinese CLIP embeddings and, in Pro mode, quality and taste. Use **Models** to import the Chinese kit, choose automatic indexing and analyze the library. Missing embeddings fall back to tags and layout.

Choose **Use preview** to combine an indexed reference with a description. Edit metadata filters such as `width>=2560 quality>=90` before refreshing. Ranked results save as snapshots. **Find pairs** previews up to 20 pairs, with distinct content across pairs. The saved album contains the selected files. Rotation uses the existing monitor policy. Older favorites with unknown dates are excluded from the six-month filter.
