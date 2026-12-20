# 参与拾景 / Contributing

建议先在 Issue 中描述复现步骤、预期行为、Windows 版本、屏幕布局与缩放。不要附上私人照片、EXIF 定位、真实路径、令牌或未经检查的日志。

使用 Windows x64、Go 和 PowerShell 7。桌面交互位于 internal/desktop。独立算法分别放在 internal/preference、internal/photolab、internal/assets、internal/spaces 和 internal/sources。为新行为增加单元测试和临时目录集成测试。运行 gofmt、`go vet ./...`、`go test -shuffle=on ./...`。提交后运行 `./privacy-check.ps1 -SelfTest -PrePush`。参见 [TESTING.md](TESTING.md)。

Use synthetic test fixtures and keep changes focused. Include steps to reproduce, Windows build, display layout, scaling, and test results. Remove personal data from all examples. Document data access and offline behavior. Only submit code and assets you can distribute under the project license.
