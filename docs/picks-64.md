# 智能甄选 4.0

## 选一批适合桌面的照片

1. 在「图片甄选」中选择本机来源目录，点右上角「智能甄选 4.0」。也可从「任务中心 → 新建任务」的评分列表进入。首次使用需从「AI 模型」安装本地 CLIP，NIMA 技术质量模型可选。
2. 在「适配屏幕」中选一块显示器，或保留「任意屏幕」。任务、模板与计划记住目标分辨率，拔掉副屏也能按原尺寸筛选。要分别为横屏和竖屏选图，可对同一目录各运行一次。
3. 默认使用增量扫描、标准强度、最低 60 分、总数上限 100、相似择优、同系列保留 1 张。上限填 0 表示不限数量。分数、比例、重复与风险条件会影响入选总数。
4. 默认勾选「仅建虚拟相册」，保留原图路径，不复制文件。图库以外的照片需要先绑定来源目录才能参与轮换。要生成副本，取消「仅建虚拟相册」，建议勾选「先复核，再复制」。如两项都不勾选，入选照片直接复制到第一个壁纸目录下的「甄选」文件夹。已有相同内容会跳过，同名不同内容会自动加序号。
5. 点「加入任务队列」。关闭任务中心后后台继续工作。需要暂停或继续时回到「任务与进度」。运行中的任务随程序正常退出保存进度，重新启动时复用已完成项目。手动暂停的任务需手动继续。
6. 在「查看报告」中选中照片，向下滚动明细查看排名、分项、标签、相似组优选及落选原因。审核后可以补选或去选。虚拟相册已生成时，修改名单后可另存新相册。

## 读懂分数

| 项目 | 默认权重 | 依据 |
| --- | ---: | --- |
| 审美匹配 | 30 | 个人评分优先，未评分图片参考审美模型、标签与本机行为偏好 |
| 构图 | 20 | 主体与纹理的重心、边缘分布及裁切风险 |
| 清晰细节 | 15 | 小尺寸预览的细节和局部对比度，有 NIMA 时加入模型技术分 |
| 光影 | 10 | 亮度分布与高光或暗部溢出 |
| 色彩 | 10 | 色彩强度与明暗对比 |
| 桌面适配 | 10 | 图像分辨率、铺满裁剪后保留的面积及左侧图标区纹理 |
| 题材多样性 | 5 | 根据本轮候选首个有效标签的出现频率计算，稀有标签加分，重复内容只计一次 |

各项按权重取加权平均，权重无需合计为 100。单项设为 0 可以取消其影响。无有效题材标签、候选只有一张不同图片或未进入批量排名时，多样性记 50 分。排名在同组择优和名额限制前计算。总分相同时，优先像素更多的照片。

标准和收藏级会拦截可能的截图、边缘水印、拼接图、明显模糊和曝光异常。文件名、模型标签、缩略图边界及纹理特征都可能影响判断。此类判断可能误判，建议看过原图再决定。使用「自定义」可放宽这些过滤。甄选不删除原图。

## English

Open **Smart picks 2.0** in the curation window or select it when creating a job. Install local CLIP first. Choose any monitor or save a specific resolution. Run separate jobs for different screens. The preset shortlists up to 100 photos, keeps one per series, and creates a virtual album. Turn off album-only mode and enable review to approve copies manually. If both options are off, the app copies selected photos to the curation folder without replacing originals.

The report shows all six photo scores plus topic diversity. Default weights are 30 for taste, 20 for composition, 15 for detail, 10 each for lighting, color and display fit, and 5 for diversity. Lower-frequency subjects receive a bonus based on distinct candidate images. Potential screenshots, collages, watermarks and blur are estimates. Review originals before accepting or overriding them. Incremental jobs reuse file analysis and recompute ranking after score or quota changes.
