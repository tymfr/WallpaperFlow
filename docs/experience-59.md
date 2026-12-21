# 拾景 5.9 · 体验指南

## 最大化和全屏浏览

- 想保留双屏同览和控制区，点标题栏的最大化按钮，或双击标题栏。再次双击可还原。
- 想专心看单张照片，先选中显示器，再按 F11，或点首页右上方迷你视图旁的全屏按钮。也可从「桌面 → 全屏浏览」进入。双击预览图片可直接打开带工具的全屏查看器。
- 按左右方向键或 Page Up / Page Down 连续翻图，Ctrl + 滚轮缩放，放大后可拖动。按 M 切换欣赏模式，按 Esc 或 F11 返回。
- 打开时保留当前照片，后续从所选屏幕的预览和轮换列表中取图。切换来源后请重新进入。手动翻页不会推进壁纸队列，定时轮换仍按原有设置运行。

## 先找到一张想用的照片

拉动主窗口边缘可以调整大小。标题区调色板提供极夜黑、月光白、极光玻璃、墨韵、暮色和随景而变。选中显示器，在图片上方核对轮换来源和匹配数量。想扩大范围时点「切回目录」。有单屏相册时，进入「桌面 → 整组历史」检查对应屏幕的绑定。

![使用内置样图的首页](home-59.png)

- 首页描述搜索支持可解释的中文和英文条件。先点「解析并预览」，确认筛选结果，再选择保存相册或开始轮换。具体条件和学习选项参见[智能图库](intelligence-59.md)。
- 点「桌面 → 轮换洞察」查看排除原因。「发现 → 那年今日」可欣赏往年同日拍摄的作品。参见[多屏、历史与画廊](wall-lab-59.md)。
- Ctrl+K 可以找文件、标签、相册和功能。图库较大时，搜索框打开期间会按需缓存已索引的文本，关闭后释放引用。节能或系统繁忙时使用普通查询。

## 对照摄影作品

1. 在「摄影 → 摄影诊断」顶部选择参考照片，下方点「选择我的作品」。也可以在「作品对比」页点「摄影诊断」。
2. 在「我的器材」登记相机、镜头、画幅系数和灯光。按题材切换人像或风光建议。EXIF 是文件记录，缺失处显示横线。右侧快门、焦距、光圈和景深是练习起点。仅在参数完整时按光线相同的假设估算 ISO。
3. 用「重心与构图」看主体轮廓、三分线和画面亮区方向。用「构图图层」进一步查看黄金分割、引导线、热图、明暗、空间层次。亮区不一定是光源，空间层次不等同于实测景深。
4. 选择「试调 50%」或「试调 100%」观察明暗、对比、冷暖和饱和度变化。试调使用缩略预览，不保存修图结果。分数表示练习照与参考照的相似程度。点「记录建议」将参数与点评追加到参考作品的本地笔记。

![摄影诊断与试调](proof-59.png)

## 整理与归档

1. 导航「图库 → 归档助手」进入工作区。可先点「图库健康中心」检查重复、相似、疑似水印、模糊、低分辨率和损坏项。连拍可点「连拍优选」逐组复核。预估空间不是已释放的空间。
2. 选择一个已绑定目录，包含其子目录。按拍摄年份、摄影主题、艺术风格或自定义规则分组。无拍摄年份时使用文件修改年，无风格标签时使用色系。点击「生成预览」查看文件名和分组。相同内容只复制一次，跳过隐藏项、不可用项和待隐私复核项。
3. 选择图库以外的本地目标目录。确认后在独立的 WallpaperFlow 批次目录中创建副本，保留 EXIF 及可能存在的定位信息。不会替换同名照片。复制过程中可以使用其他窗口。停止或关闭归档助手会保留已经复制的文件。
4. 最近一次完成的批次支持撤销和恢复。再次核验内容后，程序在目标目录和该目录的 .WallpaperFlow-Recycle 回收区之间移动这一批副本。若文件发生变化，操作停止。原片保持原位。中断的批次请手动检查。

### 自定义归档规则插件

在「设置 → 扩展与性能」编辑或粘贴 JSON。点击「保存并预览」前不会加载新规则。可通过复制编辑框内的文本分享规则。仅支持声明式分类插件，不加载外部 DLL 或脚本。

```json
{
  "version": 1,
  "name": "我的精选",
  "rules": [
    {"folder":"自然风光","anyTag":["森林","自然风光"],"minWidth":1920},
    {"folder":"横屏佳作","shape":"wide","quality":80}
  ]
}
```

每份插件最多 32 条规则，按顺序匹配首条。单条规则内部各类条件同时生效，anyTag 内部满足一项即可。quality 是本机图库质量分下限。shape 取 wide、tall、square。folder 仅能填写单层目录名。未匹配的照片跳过。

## 维护

使用「首页 → 产品维护」管理资源、诊断和索引快照。升级前单独保存原片。密码备份、偏好迁移与索引快照用途不同。更新时请参考[发布校验](release.md)。程序不要求注册，网络权限由隐私中心控制。

## English

Maximize the main window to keep all controls visible. On Home, select a display and press F11 for full-screen browsing. Use Left/Right or Page Up/Page Down, Ctrl + scroll to zoom, and press Esc or F11 to return. Browsing does not consume the wallpaper queue.

Resize the home window by its edges. The palette opens themes. Review the source and matching count above the image. Use the [smart library](intelligence-59.md) to preview a rule before saving or playing an album. See [rotation and displays](wall-lab-59.md) for per-monitor overrides.

Open Photography → Photo review, select a reference and a practice image. Compare composition or preview corrections at 50% and 100%. EXIF values come from files. Suggested settings, focus range and edits are estimates. Save the advice as a note. Original files stay intact.

Use Library → Archive assistant to preview a batch by year, theme or style. Choose a local destination outside the library. Copies retain metadata. Only the latest completed and unmodified batch supports undo and restore. Settings → Extensions & performance accepts the JSON example above. Rules are evaluated in order, the first matching folder wins. Unmatched files are skipped. No scripts run.
