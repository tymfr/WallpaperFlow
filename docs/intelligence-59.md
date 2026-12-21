# 智能图库、审美学习与一句话找图

## 从分类到轮换

在「智能图库」中选大类和细分条件，点「查看分类」。换到另一个分类并点「叠加此条件」，即可交叉筛选。例如先选「人像摄影 → 古风」，再叠加「色彩风格 → 暖色」和「桌面适配 → 横向」。一张照片能同时出现在多个分类中。分类来自本机手动标签、识别标签和图像属性，效果取决于索引完整度。

点左右箭头浏览，或点「在图库查看全部」。填写新名称后，点「保存相册」只保存当前规则，点「保存并轮换」则同时切换来源。新入库的图片在完成索引并满足规则后会加入。原片不移动。要恢复全部目录，前往「轮换管理」切换来源。

## 一句话找图

输入一句话，点「解析并预览」。例如

- 帮我找出所有穿白色衣服、背景为森林、适合做桌面的横向人像照片。
- 最近三个月加入图库、评分超过 90 分、还没有展示过的图片。
- 古风人像、暖色调、分辨率大于 2560×1440、AI 评分超过 90 分。
- 把我喜欢的古风摄影作品建立一个虚拟相册。
- 分析一下我最近喜欢的摄影作品有哪些共同特点。

前三条会生成条件，第四条还会预填相册名，最后一条会打开「私人审美」。保存和开始轮换都需要你点击按钮。可修改规则再点「更新预览」。例如 `@months-3 quality>=91 @i:never` 代表最近三个月入库、基础画质至少 91 分且从未播放。条件须同时成立。「喜欢」包括收藏或个人评分至少 90 分的图片。「适合桌面」要求横向、宽至少 1920 且高至少 1080 像素。AI 评分、个人评分与基础画质是不同条件。

本机词典支持类别、颜色、方向、入库时间、分辨率、评分等限定语法，无需云端语言模型。白衣与森林按两个标签同时匹配，无法判断衣着与人物之间的对应关系。复杂逻辑和未识别的词需要改写。不能用语句删除、移动或覆盖照片。

## 如何读懂评分

六个分项分别是构图、技术质量、色彩、画面整洁、桌面适配和个人匹配。点「评分依据」查看指标来源。未完成 AI 分析时，只显示尺寸和基础画质。若需要识别标签和分项，请在 AI 工作台准备本地图像模型并完成分析。可选 NIMA 模型为技术质量提供补充依据。分项是估计值，不能当成统计置信概率。已经打过分的作品优先显示你的评分。

## 控制学习和迁移

「审美学习」展示当前档案的近期行为信号。主动查看、手动设为桌面会影响偏好。手动换图时，15 秒内跳过给出弱负反馈，保留至少两分钟给出弱正反馈。定时轮换不计入这些停留信号。单张照片按时间段的跳过和停留统计独立保存在索引中，撤销类别信号不会更改这项统计。各档案共享最近 256 条的容量，模型按档案学习。行为记录只保留类别、事件类型和档案标识。

- 暂停会停止采集和使用这层行为信号。你仍可以收藏、打分和手动训练。
- 撤销删除当前档案最后一条行为信号。重置清空当前档案行为信号，保留评分、收藏和人工训练。
- 重训会替换当前档案的行为样本。使用有可识别类别的收藏、95 分及以上或低于 60 分的作品。同内容只取一次，最多 256 条。
- 「加密导入与导出」会打开隐私中心并勾选「仅迁移审美」。导出时设置至少 8 个字符的密码，恢复时选择备份并确认，重启后生效。迁移包括全部审美档案、个人评分及训练，保留本机目录与权限。旧版备份可能没有行为模型。
- 「启用混合推荐」按偏好 60%、探索 25%、新图 15% 分配候选，实际比例受来源、库存和冷却规则影响。

## English quick guide

Select a category in **Smart library**, then use **Add filter** to narrow the results. All rules must match. Browse the preview, name your smart album, and choose **Save** or **Save + play**. The index updates its membership without moving files. Return to folder playback in Rotation.

In **Ask library**, try “forest and portrait” or “last 3 months quality above 90 never shown”. Check the generated conditions and click **Update** after editing. This local grammar recognizes specific terms. It cannot verify spatial relationships between tagged objects or perform file operations.

Complete local image analysis to display composition, technical quality, color, clarity, desktop fit and preference. **Evidence** explains the estimates. NIMA is optional. Your rating takes precedence over the predicted total.

**Taste learning** shows profile-specific behavior signals. Quick manual skips count against a category, longer manual holds count in its favor. Timed changes are ignored. Pause, undo, retrain from favorites and ratings, or clear the current profile's signals at any time. Up to 256 recent signals are shared across profiles. **Import / export** opens the encrypted Taste only workflow. Use a password of at least eight characters. Confirm restoration and restart to apply. Your local folders and permissions stay unchanged.
