# 拾景 4.x 使用指南

## 4.0 私人审美

先给喜欢的作品评分或收藏。进入「发现 → 私人审美」，查看喜欢的作品与图库之间的差异。趋势按照片入库日期比较相邻两个 90 天，样本不足时会提示。偏好仅代表本机已分析的样本。

想多看新风格，可把探索比例调至 30% 再应用。快捷设置会启用「审美探索」并将新增配额设为 0。如需同时给新入库照片留位置，打开「桌面 → 轮换管理」设置三项比例。配额受候选数量、冷却及锁定影响。若仍只看到几张，先检查轮换来源是否选中了小相册。

## 4.1 摄影导师

全屏按 T 或打开「我也想拍」。选择自己的器材，先看取景与布光建议，拍完再对照片进行复盘。详见[摄影导师](photography-41.md)。

## 4.2 影像资产

打开「图库 → 影像资产」查看格式、容量、星级和色标。请先阅读 [XMP 读写说明](assets-42.md)。Windows 需装有对应的图像解码器。

## 4.3 桌面空间

例如，全局选择「随时间变化」，设置早 7 点、晚 8 点，间隔填 0 沿用现有设置。切到工作桌面后再次打开「桌面空间」，选择「当前虚拟桌面」「专注留白」，间隔填 15 分钟，点击「应用空间」。下次轮换开始生效。点击「跟随全局」可清除当前桌面的覆盖。若 Windows 无法提供桌面标识，可使用全局设置。安全、暂停和锁定优先。默认不开启额外偏好。

## 4.4 离线与恢复

- 先绑定本地或移动盘目录并完成索引。「图库 → 离线图库与 NAS」可按文件名或标签查询缓存。缓存可能已过期，已清理缩略图的条目只显示尺寸。重新接入后等待重新扫描。原目录迁移时点 ↗ 进入目录恢复。已绑定目录内的文件改名后，只有缺失旧路径和新路径都能按内容唯一匹配时才可继承标签、反馈与播放记录。
- 如需从 NAS 复制，先通过 Windows 映射网络驱动器，在隐私中心改为逐次询问。选中本机目标目录，输入映射盘中的完整路径并确认。本次读取使用当前系统登录，副本放在目标的 NAS 子目录，保留相对路径，同名同内容跳过。同名不同内容保留两份。停止或关闭窗口会保留已完成的副本。无后台网络同步，原片留在源端。
- 「工具 → 产品维护」可单独保存图库索引。选择快照并确认恢复后，下次启动先验证并另存当前索引。快照与本机 Windows 用户绑定，不包含原片。配置、笔记等请使用「备份与恢复」，原片单独备份。

## 4.5 维护与分发

产品维护页展示当前进程 CPU、内存和可用的本地显存使用量。显存统计使用 DXGI 的节点 0，系统无法提供时显示横线。诊断文件保存在本机。请自行检查内容后再分享。参见[更新与验证](release.md)。

## English quick start

Compare your likes with your library in My taste. Trends use the date a photo entered the library. Use Rotation to allocate separate shares for preferred, exploratory and new photos. Press T in full screen for a practice plan. Filter by rating or color in Assets. Set a global mood in Spaces, then override the current virtual desktop if needed.

Offline & NAS browses cached previews. Explicitly authorize each mapped-drive import after enabling Ask every time. Copies remain under the selected local folder. Index snapshots apply to the same Windows account and restore on the next launch. Keep your originals separately backed up. See [release verification](release.md) before installing.
