# Windows 开发与测试

## 3.9 智能轮换与专业选片

从模块根目录运行 `go vet ./...` 和 `go test -count=1 -shuffle=on -timeout 12m ./...`。可用 `go test -race ./internal/rotation ./internal/vision ./internal/visual ./internal/culling` 检查核心模块。原生集成测试使用 `go test -count=1 -run '^Test(Rotation|Focus|Vision|Cull|Gallery7VirtualGrid)' -v ./internal/desktop`。

- 轮换测试用一万条路径模拟双屏、三屏及重新打开，壁纸写入用回调替代。
- 视觉测试使用十万条合成索引做内存筛选，独立验证网格滚动。真实权重集成测试由 WALLPAPERFLOW_CLIP_TEST 指定 CLIP 文件、WF_AI_KIT_TEST 和 WALLPAPERFLOW_PICK_KIT 指定模型包目录。
- 选片测试用临时目录验证标记、导出和原片不变。欣赏测试检查缺失拍摄记录、换图、闲置隐藏与隐私锁定。
- 发布脚本从 `./cmd/wallpaperflow` 编译，验证资源时同时核对命令包与模块。安装目录的离线帮助继续使用平铺文件名。

## 3.5 摄影研习室

在 Windows x64 上运行 `go test -count=1 ./internal/photolab` 检验 EXIF、构图和九层叠加、景深和问答。用 `go test -count=1 -run '^TestPhoto' ./internal/desktop` 运行摄影模块的本机窗口、临时图库、加密缓存、标签、断点、课程和教练测试。模型调用通过测试进程模拟，不能据此断言某种真实模型可运行。可用 `go test -run '^$' -bench PhotoLibrary20k -benchmem ./internal/desktop` 复测合成数据的快照与统计开销，这不含 2 万张原图的解码。

有支持 CGO 的工具链时运行 `go test -race -run 'Test(Photo|Vision|EXIF|Coach|Optics)' . ./internal/photolab`。设置环境变量 `WF_STUDY_PREVIEW` 指向一个已存在的测试输出目录，可通过 TestPhotoStudioNativeIntegration 生成 8 张仅含示例素材的离屏截图。EXIF 展示页使用模拟参数。窗口测试不能替代真实相机文件和真实模型验证。

## 2.1 与 2.2 回归

运行 `go test -count=1 -run '^Test(Viewer|QuickSearch|Taste4|TasteReport|DailyPick)' ./internal/desktop` 检查连续预览、评分撤销、搜索隐私限制、训练与反馈、原生报告窗口、评分清除、跨日计划和系列甄选。使用隔离样本，不需要个人图片。安装包需另做隔离升级测试。使用 `.\release-check.ps1 -Seconds 40 -Pictures 500 -Catalog500k -EnforceTargets` 进行资源抽样，短时结果不能代表长期驻留。

在 Windows x64 上使用 PowerShell 7 和 Go 1.22 或更新版本。原生窗口测试需要可用的 Windows 桌面会话。测试用的视频色条和内置示例图已包含在仓库中。

~~~powershell
go mod verify
go vet ./...
go test -count=1 -timeout 8m ./...
~~~

运行单个模块或检查随机顺序下的状态隔离。

~~~powershell
go test -count=1 -run '^TestWelcome' -v ./internal/desktop
go test -count=1 -run '^Test(AI|Gallery|Catalog)' -v ./internal/desktop
.\test.ps1 -Shuffle
~~~

默认测试使用临时文件和模拟壁纸接口。真实显示器、全局快捷键、用户图片目录和可选模型的测试按环境变量启用，普通测试会跳过这些项目。运行扩展测试前，请先阅读 test.ps1 及对应的测试代码。请勿发布带个人路径或图库内容的测试输出。

## 1.2.3 评分与显示回归

运行 `go test -count=1 -run '^Test(Rating|CoverWithHeadProtection|CatalogViewerOffscreen)' ./internal/desktop`。覆盖双屏选图、全屏缩放、评分输入、撤销、重启保留、隐私与推荐方向，以及横图原图直传和竖图虚化补边。

## 1.2.1 人像显示回归

运行 `go test -count=1 -run '^Test(Head|PortraitFullFrame|RenderEXIF|SubjectFraming)' ./internal/desktop`。使用上下边缘标记检查输出 JPEG、预览与画廊，覆盖横竖屏混合、方屏、多人、接缝及全景回退。可选 WF_CROP_FIXTURE 指向公开的 astronaut.png 样本，运行 TestSubjectNative 验证 YuNet 双人检测和合成。

## 1.2.0 扩展测试

在 Windows x64 图形会话运行 `go vet ./...`、`go test -shuffle=on -count=1 ./...` 和 `go test -race -count=1 ./...`。竞态检查需要兼容的 C 编译器。通过 `./privacy-check.ps1 -SelfTest` 验证发布文件和拦截用例。

- Privacy 与 Vault 覆盖离线与授权撤销、链接路径、配置迁移、加密恢复、保险箱、锁定和窗口。Windows Hello 测试只检查系统接口，实际验证需要设备所有者操作。
- Portrait 使用合成图库验证多级目录排除、缓存复用、偏好排序、竖图、敏感内容与组合查询。可设置 WF_TEST_LOCAL_OCR=1 验证本机 OCR。releasecheck 中的样本测试需要显式配置本地路径，其输出不得加入仓库。
- Scenes 与 ArtGallery 覆盖保护保持、能耗、模拟三屏、音频与原生控件。真实共享和异构显示器需要另行验证。
- 使用 `./release-check.ps1 -Seconds 315 -Pictures 500 -Catalog -EnforceTargets` 验证定时轮换和十万条模拟索引。安装包测试详见 [发布指南](docs/release.md)。

## 1.1.0 扩展测试

~~~powershell
go test -count=1 -shuffle=on -run '^Test(Resource|ScheduledArchive|AutoBackup|CacheBudget|Github|AI|Journal|Health|Taste|Subject|Immersive)' ./internal/desktop
go test -race -count=1 -shuffle=on -timeout 8m ./...
./release-check.ps1 -Seconds 315 -Pictures 500 -Catalog -EnforceTargets
~~~

竞态检测需要启用 CGO 及兼容的 Windows C 编译器。联网检查默认跳过。设置 WF_GITHUB_PROBE=1 会只读检查 GitHub 正式版，WF_AI_ARCHIVES 可指向存有两份真实模型包的本机目录。设置 WF_AI_GITHUB_TEST=1 后运行 TestAIDownloadGitHub，会在临时配置中下载并校验两个发行附件，约 185 MB。普通集成测试使用回环 TLS 服务和模拟传输验证摘要、拒绝降级和错误恢复。

## 构建与打包

- 运行 build.ps1 进行本地构建。
- 运行 release.ps1 从源码生成 MSI 和便携包，并校验打包结果。详见 [发布指南](docs/release.md)。
- 带 packaged 等构建标记的升级配对测试、长期稳定性检查可能需要本地保存的旧版安装包。旧版产物和原始测试记录不随源码分发。

## 1.8.0 新增验证

- `go test -count=1 -run 'Test(DNA|Fallback|Selection|SavedFrame|PairChoice|HomeControls|Privacy)' ./internal/desktop` 检查本机学习、加密删除、独立便携副本校验、甄选和多屏构图。设置 WF_CROP_FIXTURE 指向公开的 NASA astronaut PNG，可验证真实模型推理。
- `go test -tags recoverycheck -run '^TestPrivacyUpgradeScale$' ./internal/desktop` 使用临时数据库验证迁移、读取和恢复。
- `go test -tags releasecheck -run '^Test(Health20000|ReleaseProcessStartup|ReleaseDisplayLayout|ReleaseScaledDashboardText)$' ./internal/desktop` 检查启动及不同缩放布局。Windows Server 持续集成不能代替客户机实测。

## 个人审美模型 2.0

`go test -count=1 -run '^Test(Mesh|DNA)' -v ./internal/desktop` 检查几何质量、多个偏好组、分项反馈、加密存储、旧版升级、关闭清除、排序、甄选和原生人像专训控件。WF_CROP_FIXTURE 可指定公开 NASA astronaut PNG，运行 YuNet 和 478 点实际推理测试。测试在临时配置目录中完成。转换数值校验见 [模型说明](tools/models/README.md)。

## 2.0.0 发布前验证

- 运行 `go test -shuffle=on -count=1 ./...`，并在有 C 编译器的环境运行 `go test -race ./...`。包含分项反馈、评测留出、比例迁移、虚拟甄选、多屏组合和损坏增量包回退用例。
- 运行 `./release-check.ps1 -Catalog500k -Pictures 500 -Seconds 315 -EnforceTargets`。50 万条是内存数据库的合成元数据。驻留测试独立使用合成 PNG、模拟双屏及屏幕外窗口，不代表 50 万张实图分析耗时。
- 在 Windows 10 和 11 分别传入 -RequireWindows 10 或 11。长时间驻留另加 -SevenDays。短测不能替代长测。Windows Hello 成功解锁需要在支持设备上由用户操作确认。

## 2.3 至 2.6 回归

使用 `go test -count=1 -timeout 5m -run '^Test(Taste5|Visual24|Spotlight|Organizer|Pressure|TransferOnly|OfflineGuide|ExitUpgrade)' ./internal/desktop` 验证多档案切换、盲测、新查看器、私密筛选、查重样本、跨设备恢复和压力策略。配合完整 go test、竞态检测、隔离 MSI 生命周期与本机检查。连续驻留使用 `.\release-check.ps1 -SevenDays`，需测试进程持续运行七天。

## 2.7 至 2.9 回归

执行 `go test -count=1 -timeout 5m -run '^Test(People|Taste6|RuleReview|Pipeline|Visual28|MiniModes)' ./internal/desktop`。可设置 WF_CROP_FIXTURE 指向公开的 astronaut.png 测试图，额外验证本机检测、对齐、压缩与裁剪变体、无姓名聚类、手动改名、缓存和拆分。严禁把私人测试素材放入发行包。用 `.\release-check.ps1 -Seconds 40 -Pictures 500 -CatalogMillion -EnforceTargets` 测试 100 万条合成元数据与短时驻留，不等同于百万张照片推理实测。
