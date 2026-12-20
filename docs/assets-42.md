# 影像资产 · Photo assets

## 使用方法

1. 在主界面的「图库」菜单选择「影像资产」。上方显示已索引的文件数量、总大小、扩展格式大小和完全重复副本大小。统计使用逻辑文件长度，硬链接等情况会影响实际可回收空间。
2. 按格式、星级或色标筛选，输入部分文件名后点「搜索文件名」。双击列表项可预览。选择未评星、1 至 5 星或拒绝，以及红、黄、绿、蓝、紫色标或无色标，点「保存本机标记」。相同内容的文件共享本机标记。拒绝是分类标记，不会删除原片或改写个人审美评分。
3. JPG、JPEG、PNG、BMP 使用内置图像读取路径。CR3、NEF、ARW、DNG、HEIC、HEIF、AVIF 和 WebP 通过 Windows Imaging Component 读取首帧。能否读取及实际分辨率取决于系统解码扩展、相机型号与编码方式，部分 RAW 仅返回嵌入预览。缺少支持时，安装对应的 Windows 图像或视频扩展，点「重试解码」，等扫描完成后点「刷新索引」。基础格式仍适用于安全壁纸。
4. 「导入 XMP」读取相邻文件中的标准 xmp:Rating 和 xmp:Label 属性，保存到本机。支持整数 −1 至 5 和常用中英文颜色名，缺失字段沿用当前选择。自定义颜色名或重复字段会提示不兼容。仅支持不超过 4 MiB 的侧车。
5. 「导出 XMP」将当前选择写入所选原片旁的独立文件。相机原片优先使用同名侧车（如 IMG_001.xmp），其他格式优先保留原扩展名（如 IMG_001.jpg.xmp）。导入时找不到首选文件才尝试另一命名方式。导出只创建或更新本应用标准格式的侧车，已有第三方或手工修改的文档保持原样。仅支持本机普通磁盘文件。导出的 XMP 是明文，复制照片时请留意是否一起分享。

## Quick guide

Open **Library → Photo assets**. Storage totals use logical file sizes, including duplicate copies. They do not predict recoverable disk space. Filter by format, rating, or label and search by filename. Double-click to view an original. **Save locally** records stars and labels by image content. Reject marks do not delete files or alter personal scores.

Windows Imaging Component supplies first-frame decoding for CR3, NEF, ARW, DNG, HEIC, HEIF, AVIF and WebP. Support and resolution vary by installed codecs, camera and encoding. Some RAW formats expose only an embedded preview. After installing the relevant Windows extensions, choose **Retry codecs** and then **Refresh list** when indexing finishes.

**Import XMP** reads a local sidecar up to 4 MiB. It supports integer xmp:Rating values from −1 through 5 and standard xmp:Label colours. Missing fields retain the current selection. **Export XMP** creates a plain-text sidecar next to the selected local original, using IMG_001.xmp for camera RAW or IMG_001.jpg.xmp for other formats. Only an unchanged WallpaperFlow-format sidecar is eligible for replacement. Foreign metadata and original photos stay intact.
