# Windows 开发与测试

在 Windows x64 上使用 PowerShell 7 和 Go 1.22 或更新版本。原生窗口测试需要可用的 Windows 桌面会话。测试用的视频色条和内置示例图已包含在仓库中。

~~~powershell
go mod verify
go vet ./...
go test -count=1 -timeout 8m ./...
~~~

运行单个模块或检查随机顺序下的状态隔离。

~~~powershell
go test -count=1 -run '^TestWelcome' -v .
go test -count=1 -run '^Test(AI|Gallery|Catalog)' -v .
.\test.ps1 -Shuffle
~~~

默认测试使用临时文件和模拟壁纸接口。真实显示器、全局快捷键、用户图片目录和可选模型的测试按环境变量启用，普通测试会跳过这些项目。运行扩展测试前，请先阅读 test.ps1 及对应的测试代码。请勿发布带个人路径或图库内容的测试输出。

## 1.1.0 扩展测试

~~~powershell
go test -count=1 -shuffle=on -run '^Test(Resource|ScheduledArchive|AutoBackup|CacheBudget|Github|AI|Journal|Health|Taste|Subject|Immersive)' .
go test -race -count=1 -shuffle=on -timeout 8m ./...
./release-check.ps1 -Seconds 315 -Pictures 500 -Catalog -EnforceTargets
~~~

竞态检测需要启用 CGO 及兼容的 Windows C 编译器。联网检查默认跳过。设置 WF_GITHUB_PROBE=1 会只读检查 GitHub 正式版，WF_AI_ARCHIVES 可指向存有两份真实模型包的本机目录。设置 WF_AI_GITHUB_TEST=1 后运行 TestAIDownloadGitHub，会在临时配置中下载并校验两个发行附件，约 185 MB。普通集成测试使用回环 TLS 服务和模拟传输验证摘要、拒绝降级和错误恢复。

## 构建与打包

- 运行 build.ps1 进行本地构建。
- 运行 release.ps1 从源码生成 MSI 和便携包，并校验打包结果。详见 [发布指南](release.md)。
- 带 packaged 等构建标记的升级配对测试、长期稳定性检查可能需要本地保存的旧版安装包。旧版产物和原始测试记录不随源码分发。
