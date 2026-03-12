# 修改说明
这次发布是对tencent-CDN存在的问题进行的第一期优化。
菲律宾网络特点：网络波动剧烈，丢包率高，热点拥塞严重。
当前tencent-CDN存在下面的问题：
1. 时延大且波动剧烈(800ms ~ 5s)，抗弱网能力差。
2. 碰到网络拥堵，反复重连，恢复时间过长。
3. 网络侧转码费用高，并且网络侧实现的ABR自适应业务效果不佳。
## 第一期修改要点:
1. 调整obs推流/编码参数：gop由1s改为2s以减少I帧对网络的冲击;推流协议由rtmp改为srt以降低延迟，增强弱网抗性。
2. obs同时推3+1个流(3个HD/SD/LD竖屏流 + 1个SD横屏流)，取消网络侧转码。
虽然上行流量由2M+1M增加到2M+1M+0.4M+1M，增加46%，但是由于流量费率远低于转码费率，因此账单预测有30%左右的明显降低。
3. LD流由360x640提升为540x960，码率不变。

# multi-obs-launcher软件操作说明
multi-obs-launcher is included a portable obs-32.0.2 version以及4组推流参数。
点击obs-32.0.2\64bit\multi-obs-gui-launcher.exe 运行。
config file is config/manifest.json.
预设置了多路流，需要的流enabled设置true，不需要的配置为false
    {
      "name": "gsp2w-fwv-hd4",
      "profile": "1080p_h264_2mbps",
      "enabled": true    # 使能
    },
how to config obs?
启动后，obs最小化到托盘。参数已经配置好，但是不同的硬件，采集和编码设备不同。需要进入每个obs子进程进行确认。
确认一次就行，调整后的参数会自动保存。各个obs之间参数不会相互混淆。
[图片]
- **对其他模块的需求**
1. 配置管理后台需要重新配置推流地址（auto，1080P, 720P, 360P）。auto地址暂时没有了，直接用720P地址。
2. 横屏地址没有变，还是一路720P。

# 测试说明
1. 现场找空闲时刻，解压multi-obs-launcher进行测试。
测试不会影响原来的obs软件配置，对现在的视频流也不会有影响(地址不同)。
Demo-player: https://playback.lottoplay.io/demo-player/index.html
先选择流：gsp2w-fwv-hd4, gsp2w-fwv-sd4, gsp2w-fwv-ld4, gsp2w-fwh-sd4
这4个流的名称可以从config/manifest.json中看到。
选好后，点击generatePlayUri按键。可以看到生成播放地址，点击播放按键。


# modificaton history
v1.0.1 2025/12/10
增量方式进行更新multi-obs推流工具: config.zip解压后copy到当前运行的multi-obs-launcher目录，然后重启multi-obs-launcher.exe并确认obs推流正常。
修改要点：增加兼容&优化原来的竖屏/横屏推流，打开audio_64kbps兜底推流。

v1.0.1 2025/12/4
1. change audio_only to audio_64kbps. 
2. 自动更新tencent云直播推流地址，避免过期. 
3. 集成NDI-plugin
这次不会更新config/，避免覆盖调整过的obs settings。沿用v1.0.0的config/。
Clumsy模拟重度弱网：丢包 30%，延迟 150ms，SRT也可以流畅播放，比RTMP强许多。

配置管理后台需要重新配置推流地址（auto，1080P, 720P, 360P），前端也要配合修改。
推流地址:
Demo-player: https://playback.lottoplay.io/demo-player/index.html
选择流：gsp2w-fwv-hd4(1080P), gsp2w-fwv-sd4(720P), gsp2w-fwv-ld4(360P), gsp2w-fwh-sd4(横屏)
点击Generate PlayUri就可以获得。Auto流是默认，默认用1080P流地址吧。

webrtc://play.numericgame.ph/live/gsp2w-fwv?tabr_bitrates=,d720p,d360p&tabr_start_bitrate=&tabr_control=fixed;webrtc://play.numericgame.ph/live/gsp2w-fwv?tabr_bitrates=,d720p,d360p&tabr_start_bitrate=&tabr_control=auto;https://play.numericgame.ph/live/gsp2w-fwh.flv

配置template: AUTO;1080P;720P;360P;lobby;apiKey
实际配置:
webrtc://play.oneclickdev.io/live/gsp2w-fwv-hd4;webrtc://play.oneclickdev.io/live/gsp2w-fwv-hd4;webrtc://play.oneclickdev.io/live/gsp2w-fwv-sd4;webrtc://play.oneclickdev.io/live/gsp2w-fwv-ld4;webrtc://play.oneclickdev.io/live/gsp2w-fwh-sd4;${apiKey}
每个流地址后自行附加"?txSecret=cdd1a9649450d1dd9e5ae3c886e5cd63&txTime=6A1B9E21"


