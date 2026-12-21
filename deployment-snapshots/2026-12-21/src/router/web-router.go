package router

import (
	"bytes"
	"embed"
	"net/http"
	"os"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/controller"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/gin-contrib/gzip"
	"github.com/gin-gonic/gin"
)

// WebAssets holds the embedded dashboard frontend assets.
type WebAssets struct {
	BuildFS   embed.FS
	IndexPage []byte
}

func SetWebRouter(router *gin.Engine, assets WebAssets, pluginDispatcher gin.HandlerFunc) {
	frontendFS := common.EmbedFolder(assets.BuildFS, "web/dist")
	compress := gzip.Gzip(gzip.DefaultCompression)
	legacy, account := assets.IndexPage, assets.IndexPage
	if page, err := assets.BuildFS.ReadFile("web/dist/account-rc52.html"); err == nil {
		legacy = withDashboardNavigation(legacy, false)
		account = withDashboardNavigation(page, true)
	}

	if country := strings.ToUpper(strings.TrimSpace(os.Getenv("LOCAL_GEOIP_COUNTRY"))); len(country) == 2 {
		router.GET("/cdn-cgi/trace", func(c *gin.Context) {
			c.Data(http.StatusOK, "text/plain; charset=utf-8", []byte("loc="+country+"\n"))
		})
	}

	router.NoRoute(
		pluginDispatcher,
		middleware.RouteTag("web"),
		func(c *gin.Context) {
			// ServeFrontendFiles sends build files already compressed.
			if !frontendFS.Exists("/", c.Request.URL.Path) {
				compress(c)
			}
		},
		middleware.AccessTokenAudit(),
		middleware.GlobalWebRateLimit(frontendFS),
		middleware.Cache(),
		middleware.ServeFrontendFiles(frontendFS),
		func(c *gin.Context) {
			if strings.HasPrefix(c.Request.RequestURI, "/v1") || strings.HasPrefix(c.Request.RequestURI, "/api") || strings.HasPrefix(c.Request.RequestURI, "/assets") {
				controller.RelayNotFound(c)
				return
			}
			c.Header("Cache-Control", "no-cache")
			page := legacy
			if usesAccountConsole(c.Request.URL.Path) {
				page = account
			}
			c.Data(http.StatusOK, "text/html; charset=utf-8", page)
		},
	)
}

// Keep the custom storefront and studios. Security-sensitive account and
// management actions must use the dashboard that implements scoped proofs.
var accountSections = []string{"profile", "security", "users", "channels", "request-processing", "task-plugins"}

func usesAccountConsole(path string) bool {
	if strings.TrimRight(path, "/") == "/channels/status" {
		return false
	}
	section, _, _ := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	for _, name := range accountSections {
		if section == name {
			return true
		}
	}
	return false
}

// A client router can change the URL without requesting the other HTML entry.
// Reload only when crossing between dashboards. Both reuse the same origin's
// regular refresh flow, and no tokens are copied into the URL or storage.
func withDashboardNavigation(page []byte, account bool) []byte {
	sections, err := common.Marshal(accountSections)
	if err != nil {
		panic(err)
	}
	current := "false"
	if account {
		current = "true"
		// The storefront adds a mode switch next to the account actions. Let
		// the flexible brand area give up space before the actions wrap.
		toolbar := `<style data-yisama-toolbar>@media(min-width:1024px){
header div.ms-auto:has(>a[data-yisama-simple-mode]){flex:0 0 auto!important;min-width:max-content}
header a[data-yisama-simple-mode]{flex:none!important;white-space:nowrap!important}
}</style>`
		page = bytes.Replace(page, []byte("</head>"), []byte(toolbar+"</head>"), 1)
	}
	bridge := `<script data-yisama-navigation>(function(){
const routes=new Set(` + string(sections) + `),account=` + current + `;
const crosses=()=>{const path=location.pathname.replace(/\/+$/,'');
  return (path!=='/channels/status'&&routes.has(path.split('/')[1]))!==account};
function sync(){ if(crosses())location.reload(); }
for(const name of ['pushState','replaceState']){
  const original=history[name];
  history[name]=function(...args){const result=original.apply(this,args);sync();return result};
}
addEventListener('popstate',sync);
addEventListener('pageshow',function(event){if(event.persisted)sync()});
})();</script>`
	return bytes.Replace(page, []byte("</head>"), []byte(bridge+"</head>"), 1)
}
