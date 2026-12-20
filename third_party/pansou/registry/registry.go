package registry

import (
	_ "pansou/plugin/488run"
	_ "pansou/plugin/5266ys"
	_ "pansou/plugin/ahhhhfs"
	_ "pansou/plugin/aikanzy"
	_ "pansou/plugin/aipan"
	_ "pansou/plugin/alupan"
	_ "pansou/plugin/ash"
	_ "pansou/plugin/bixin"
	_ "pansou/plugin/btbtlb"
	_ "pansou/plugin/buerchen"
	_ "pansou/plugin/cyg"
	_ "pansou/plugin/daishudj"
	_ "pansou/plugin/diduan"
	_ "pansou/plugin/discourse"
	_ "pansou/plugin/djgou"
	_ "pansou/plugin/duanjuw"
	_ "pansou/plugin/duoduo"
	_ "pansou/plugin/dy4k"
	_ "pansou/plugin/dygang"
	_ "pansou/plugin/dyyj"
	_ "pansou/plugin/dyyjpro"
	_ "pansou/plugin/erxiao"
	_ "pansou/plugin/erxiaopan"
	_ "pansou/plugin/feikuai"
	_ "pansou/plugin/gaoqing888"
	_ "pansou/plugin/gying"
	_ "pansou/plugin/haisou"
	_ "pansou/plugin/haitunsou"
	_ "pansou/plugin/hdmoli"
	_ "pansou/plugin/hdr4k"
	_ "pansou/plugin/hjzhencai"
	_ "pansou/plugin/huban"
	_ "pansou/plugin/hunhepan"
	_ "pansou/plugin/ikantv"
	_ "pansou/plugin/jikepan"
	_ "pansou/plugin/jsnoteclub"
	_ "pansou/plugin/jupansou"
	_ "pansou/plugin/jutoushe"
	_ "pansou/plugin/kkmao"
	_ "pansou/plugin/kkv"
	_ "pansou/plugin/kpkuang"
	_ "pansou/plugin/labi"
	_ "pansou/plugin/leijing"
	_ "pansou/plugin/leso"
	_ "pansou/plugin/libvio"
	_ "pansou/plugin/lingjisp"
	_ "pansou/plugin/lou1"
	_ "pansou/plugin/meitizy"
	_ "pansou/plugin/melost"
	_ "pansou/plugin/miaoso"
	_ "pansou/plugin/mikuclub"
	_ "pansou/plugin/miosou"
	_ "pansou/plugin/mizixing"
	_ "pansou/plugin/muou"
	_ "pansou/plugin/nsgame"
	_ "pansou/plugin/ouge"
	_ "pansou/plugin/pan365"
	_ "pansou/plugin/pan666"
	_ "pansou/plugin/panlian"
	_ "pansou/plugin/pansearch"
	_ "pansou/plugin/panta"
	_ "pansou/plugin/panwiki"
	_ "pansou/plugin/panyq"
	_ "pansou/plugin/panzun"
	_ "pansou/plugin/pianku"
	_ "pansou/plugin/qingying"
	_ "pansou/plugin/qiwei"
	_ "pansou/plugin/qqpd"
	_ "pansou/plugin/quark4k"
	_ "pansou/plugin/quarkres"
	_ "pansou/plugin/quarksoo"
	_ "pansou/plugin/quarktv"
	_ "pansou/plugin/qupanshe"
	_ "pansou/plugin/qupansou"
	_ "pansou/plugin/rrbt"
	_ "pansou/plugin/sdso"
	_ "pansou/plugin/shandian"
	_ "pansou/plugin/sopanya"
	_ "pansou/plugin/sousou"
	_ "pansou/plugin/susu"
	_ "pansou/plugin/ting77"
	_ "pansou/plugin/wanou"
	_ "pansou/plugin/weibo"
	_ "pansou/plugin/woniu"
	_ "pansou/plugin/wuji"
	_ "pansou/plugin/xb6v"
	_ "pansou/plugin/xdpan"
	_ "pansou/plugin/xdyh"
	_ "pansou/plugin/xiaoji"
	_ "pansou/plugin/xiaokupan"
	_ "pansou/plugin/xiaoyu"
	_ "pansou/plugin/xiaozhang"
	_ "pansou/plugin/xinjuc"
	_ "pansou/plugin/xuexizhinan"
	_ "pansou/plugin/xys"
	_ "pansou/plugin/yingso"
	_ "pansou/plugin/yiove"
	_ "pansou/plugin/ypfxw"
	_ "pansou/plugin/yuhuage"
	_ "pansou/plugin/yulinshufa"
	_ "pansou/plugin/yunso"
	_ "pansou/plugin/yunsou"
	_ "pansou/plugin/zhizhen"
	_ "pansou/plugin/zlxapp"
	_ "pansou/plugin/zxzj"
)

var BuiltinPlugins = []string{
	"488run",
	"5266ys",
	"ahhhhfs",
	"aikanzy",
	"aipan",
	"alupan",
	"ash",
	"bixin",
	"btbtlb",
	"buerchen",
	"cyg",
	"daishudj",
	"diduan",
	"discourse",
	"djgou",
	"duanjuw",
	"duoduo",
	"dy4k",
	"dygang",
	"dyyj",
	"dyyjpro",
	"erxiao",
	"erxiaopan",
	"feikuai",
	"gaoqing888",
	"gying",
	"haisou",
	"haitunsou",
	"hdmoli",
	"hdr4k",
	"hjzhencai",
	"huban",
	"hunhepan",
	"ikantv",
	"jikepan",
	"jsnoteclub",
	"jupansou",
	"jutoushe",
	"kkmao",
	"kkv",
	"kpkuang",
	"labi",
	"leijing",
	"leso",
	"libvio",
	"lingjisp",
	"lou1",
	"meitizy",
	"melost",
	"miaoso",
	"mikuclub",
	"miosou",
	"mizixing",
	"muou",
	"nsgame",
	"ouge",
	"pan365",
	"pan666",
	"panlian",
	"pansearch",
	"panta",
	"panwiki",
	"panyq",
	"panzun",
	"pianku",
	"qingying",
	"qiwei",
	"qqpd",
	"quark4k",
	"quarkres",
	"quarksoo",
	"quarktv",
	"qupanshe",
	"qupansou",
	"rrbt",
	"sdso",
	"shandian",
	"sopanya",
	"sousou",
	"susu",
	"ting77",
	"wanou",
	"weibo",
	"woniu",
	"wuji",
	"xb6v",
	"xdpan",
	"xdyh",
	"xiaoji",
	"xiaokupan",
	"xiaoyu",
	"xiaozhang",
	"xinjuc",
	"xuexizhinan",
	"xys",
	"yingso",
	"yiove",
	"ypfxw",
	"yuhuage",
	"yulinshufa",
	"yunso",
	"yunsou",
	"zhizhen",
	"zlxapp",
	"zxzj",
}
