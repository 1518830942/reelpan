package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/1518830942/reelpan/internal/checker"
	"github.com/1518830942/reelpan/internal/config"
	"github.com/1518830942/reelpan/internal/engine"
	"github.com/1518830942/reelpan/internal/imgproxy"
	"github.com/1518830942/reelpan/internal/media"
	"github.com/1518830942/reelpan/internal/netrouter"
	"github.com/1518830942/reelpan/internal/server"
	"github.com/1518830942/reelpan/internal/store"
)

func main() {
	cfg := config.Load()

	showVersion := flag.Bool("version", false, "显示版本号并退出")
	flag.StringVar(&cfg.Host, "host", cfg.Host, "HTTP 监听地址")
	flag.IntVar(&cfg.Port, "port", cfg.Port, "HTTP 监听端口")
	flag.StringVar(&cfg.DataDir, "data-dir", cfg.DataDir, "本地数据与缓存目录")
	flag.Parse()

	if *showVersion {
		fmt.Printf("ReelPan v%s\n", config.AppVersion)
		return
	}

	st, err := store.Open(cfg.DataDir, store.DefaultSettings(cfg.InitialProxyURL, cfg.EnableBuiltinPS))
	if err != nil {
		log.Fatalf("[reelpan] 初始化数据库失败: %v", err)
	}
	defer st.Close()

	settings := st.GetSettings()
	activeProxy := settings.ProxyURL
	if cfg.InitialProxyURL != "" && activeProxy == "" {
		activeProxy = cfg.InitialProxyURL
	}

	router := netrouter.NewRouter(activeProxy)
	mediaSvc := media.NewService(st, router)

	imgProxy, err := imgproxy.New(cfg.DataDir, router)
	if err != nil {
		log.Fatalf("[reelpan] 初始化图片代理失败: %v", err)
	}

	eng, err := engine.New(st, router, engine.Options{
		DataDir:              cfg.DataDir,
		EnableEmbeddedPanSou: cfg.EnableBuiltinPS,
		AliasResolver:        mediaSvc.ResolveAliases,
	})
	if err != nil {
		log.Fatalf("[reelpan] 初始化检索引擎失败: %v", err)
	}
	defer eng.Close()

	chk := checker.New(cfg.DataDir, st, router)
	defer chk.Close()

	srvHandler, err := server.New(server.Dependencies{
		Config:          cfg,
		Store:           st,
		Router:          router,
		Media:           mediaSvc,
		Engine:          eng,
		Checker:         chk,
		ImgProxy:        imgProxy,
		BuiltinPSActive: cfg.EnableBuiltinPS,
	})
	if err != nil {
		log.Fatalf("[reelpan] 初始化 HTTP 服务失败: %v", err)
	}

	baseCtx, stopSignals := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stopSignals()

	addr := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
	httpServer := server.StartContext(baseCtx, addr, srvHandler)

	effProxy, proxySrc := router.EffectiveProxy()
	fmt.Printf("[reelpan] 影盘 ReelPan v%s 已启动\n", config.AppVersion)
	fmt.Printf("  - 数据目录: %s\n", cfg.DataDir)
	fmt.Printf("  - 海外代理: %s (%s，国内影视与网盘强制直连)\n", nonEmpty(netrouter.RedactProxyURL(effProxy), "直连"), proxySrc)
	fmt.Printf("  - 本机访问: http://127.0.0.1:%d\n", cfg.Port)
	if cfg.Host == "0.0.0.0" || cfg.Host == "::" || cfg.Host == "" {
		for _, ip := range detectLANIPv4s() {
			fmt.Printf("  - 局域网访问: http://%s:%d\n", ip, cfg.Port)
		}
	}

	errCh := make(chan error, 1)
	go func() {
		if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			log.Fatalf("[reelpan] HTTP 服务启动失败: %v", err)
		}
	case <-baseCtx.Done():
		fmt.Println("\n[reelpan] 收到退出信号，正在保存数据并优雅关闭...")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}
}

func nonEmpty(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

func detectLANIPv4s() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []string
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipNet, ok := a.(*net.IPNet)
			if !ok || ipNet.IP == nil {
				continue
			}
			ip4 := ipNet.IP.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4[0] == 169 {
				continue
			}
			out = append(out, ip4.String())
		}
	}
	return out
}
