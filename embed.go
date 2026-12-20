package reelpan

import "embed"

// WebDistFS 内嵌前端构建产物（web/dist），保证单个可执行程序在任意目录下直接启动均可提供完整界面。
//
//go:embed all:web/dist
var WebDistFS embed.FS
