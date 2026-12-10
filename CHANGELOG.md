# 更新日志 / Changelog

简体中文在前，English below each version.

## 2.6.1 · 2026-12-10

这一版让 Berth 和 Wharf 配对后，两个方向都能直接免登录跳转，不用再事后手动对应用户。

### Wharf 配对
- 配对时会自动把同意配对的 Wharf 管理员和发起配对的 Berth 用户对应起来。从 Wharf 点「打开 Berth」、从 Berth 点「打开 Wharf」，都能直接登录。
- 用户对应改为以 Wharf 一侧为准：在 Wharf「用户对应」里设置一次，两个方向都能用。已经配对好的不用重新配对。
- 手动设过的对应不会被覆盖；旧版 Wharf 照常配对，按 Berth 这边的对应登录。

---

This release lets Berth and Wharf sign you in both ways right after pairing, without mapping users by hand afterwards.

- **Wharf pairing**
  - Pairing maps the Wharf admin who allowed it to the Berth user who started it, so "Open Berth" in Wharf and "Open Wharf" in Berth both sign you straight in.
  - User mapping now follows Wharf: set it once in Wharf's "User mapping" and it works both ways. Existing pairings don't need to pair again.
  - Mappings set by hand are kept.
  - Older Wharf versions still pair as before and use Berth's own mapping.

## 2.6.0 · 2026-12-08

这一版我们从一台全新的服务器开始，像普通用户一样把常用功能完整用了一遍：安装、网站、应用商店、数据库、文件、备份、防火墙、通知和成员权限。路上碰到的 66 处不顺手、报错和隐患全部修好了。最重要的几件：商店里的应用装好后不再有空密码或默认密码；数据库的系统库不会再被误删；备份任务能正常保存，在 Fedora、RHEL 这类系统上也能恢复；操作失败时不会再提示「完成」。

### 安全
- File Browser 装好后不再能用 admin/admin 登录，WireGuard Easy 的管理页也不再没有密码。两个应用都会自动生成管理员密码，旧版本升级时也会补上。
- 装完应用会告诉你怎么第一次登录：自动生成的密码在哪里看，哪些应用要在几分钟内建好管理员。
- 数据库里的系统库（mysql、information_schema 等）单独放在后面，只能导出，不能删除或导入。
- 删除直接装在系统上的数据库前，也会先留一份备份。

### 操作结果说实话
- 操作失败时只显示失败原因，填好的表单原样保留，不会再提示「安装完成」或者直接关掉窗口。
- 防火墙改动如果 60 秒内没确认、被自动恢复，任务记录里会标成「已撤销」，不再显示「已完成」。
- 防火墙预览只列出真正要改的规则，不再看起来像要删光整个封禁名单。规则用你选的语言写，比如「拒绝 TCP 8543，来源：任何来源」。

### 备份
- 新建备份任务可以正常保存了。
- 在开了 SELinux 的系统（Fedora、RHEL 系）上，恢复演练和还原不再必定失败。出错时会写出真正的原因。
- 「备份什么」里可以直接勾选网站和直接装在系统上的数据库，库名从列表里选。面板自己的服务不再出现在列表里。
- 第一次添加备份目的地时，缺少的备份工具会自动装好。目的地和任务的名字可以留空，定时会用「每天 03:00」这样的说法写出来。
- 还原时显示短的快照编号，方便核对。

### 网站和应用商店
- 网站入口还没装时也能直接新建网站，Berth 会顺手把入口装好。静态网站会建好自己的文件夹。
- 应用默认在内网能打开，不再只限本机。应用时区跟随服务器，不再固定为香港时间。
- 端口填错会当场标红；再装一份同样的应用时，会自动换一个名字和一个空闲端口。
- 新建数据库时可以顺手建一个同名用户，密码只显示一次。
- 「全部应用」改名为「直装应用」，几十个容器应用不再藏在第二个标签里。全站统一叫「网站」。

### 更清楚的提示
- 任务列表在标题后写出操作对象，例如「安装应用 · filebrowser」，不会再有好几条一模一样的记录。
- 告警通知写成完整的话，不再出现原始 JSON 或英文代号。计划任务一直失败时，告警会更新次数和时间。
- 没有权限时会写出缺的是哪一项，叫法和成员页一致，例如「应用商店 · 安装」。
- 在侧栏切换语言后，面板发出的报错和告警也换成同一种语言。

### 其他改进
- 首页、设置向导、文件、分享和计划任务里的空状态都会告诉你下一步怎么做。
- 修好了这些问题：
  - 「应用数据」常用位置是坏链接；
  - 手机上无法添加到主屏幕；
  - 手机顶栏显示「local」；
  - Xray 停用后面板误报容器停止；
  - 本机解析不到的域名被报成网站打不开。

---

For this release we started from a fresh server and used Berth the way an ordinary user would. We went through installing, websites, the app store, databases, files, backups, the firewall, notifications and member permissions. Everything that got in the way along the route is fixed: 66 rough edges, errors and risks. The most important fixes: store apps no longer come up with an empty or default password, and system databases can no longer be deleted by mistake. Backup jobs save correctly and restore on Fedora and RHEL-family systems. A failed action no longer says "done".

- **Security**
  - File Browser no longer accepts admin/admin.
  - WireGuard Easy's admin page is no longer open without a password. Both apps now get a generated admin password, and existing installs get one when they upgrade.
  - After an install, Berth tells you how to sign in for the first time.
  - System databases (mysql, information_schema and the like) are listed last and can only be exported, not deleted or imported.
  - Databases installed directly on the system are backed up before they are deleted.
- **Honest results**
  - A failed action shows only the reason and keeps your form as it was.
  - A firewall change that rolled back after 60 seconds without confirmation is marked "reverted".
  - The firewall preview lists only the rules that actually change, written in your language.
- **Backups**
  - New backup jobs save correctly.
  - Drills and restores no longer always fail on SELinux systems (Fedora, RHEL family), and when something goes wrong you see the real cause.
  - Websites and databases installed on the system can be picked directly, and the panel's own services are no longer listed.
  - Missing backup tools are installed the first time you add a destination.
  - Names can be left empty, and schedules read as "every day at 03:00".
  - Restores show a short snapshot ID.
- **Websites and the store**
  - You can create a website before the website entry is installed; Berth sets the entry up for you.
  - Static sites get their own folder.
  - Apps are reachable on the local network by default and use the server's time zone.
  - Bad ports are flagged right in the form, and a second copy of an app gets a free name and port.
  - Creating a database can create a matching user in the same step.
- **Clearer wording**
  - Tasks name what they act on.
  - Alerts read as full sentences and keep counting while a scheduled job keeps failing.
  - Permission errors name the missing permission the way the members page does.
  - Switching the language in the sidebar also switches the panel's messages.
- **Other improvements**
  - Empty pages say what to do next.
  - Fixed these problems:
    - a broken "App data" shortcut;
    - "Add to Home Screen" not working on phones;
    - "local" in the mobile header;
    - a false "container stopped" alert after Xray is turned off;
    - sites reported down when only this server couldn't resolve their name.

## 2.5.1 · 2026-12-06

这一版修好了全新安装时最容易卡住的地方：在小内存的新服务器上，网站入口现在几秒就能装好。商店里把应用设成公网访问时，如果网站入口还没就绪，会顺手先把它装好，不会再出现「显示完成、其实没建站点」的情况。

### 安装更顺
- 全新安装时，网站入口不会再卡在「安装中」：下载的镜像改放磁盘临时目录，加载镜像时也不再占用 agent 的内存额度。
- 原生应用下载、迁移时导入镜像，同样不再挤占 agent 的内存。

### 商店和开发空间
- 选择公网访问时，如果网站入口没在运行，会在同一次安装里先把它装好、启动，再建站点；预览里会提前说明。

### 细节
- 防火墙开机服务装好后立即启动，面板服务列表不再误报防火墙没在运行。
- 英文界面里的列表改用英文逗号分隔，不再夹着中文顿号。

---

This release fixes the spot where fresh installs got stuck most: on a new small server the website entry now installs in seconds. Making a store app public when the website entry isn't ready now sets the entry up first, instead of reporting success without the site.

- **Smoother installs**: the website entry no longer hangs at "installing" on a fresh server — the downloaded image goes to an on-disk temporary folder, and loading it no longer counts against the agent's memory budget. Native app downloads and image imports during migration no longer squeeze the agent's memory either.
- **Store and dev spaces**: with public access, if the website entry isn't running, the same install sets it up and starts it before making the site; the preview says so up front.
- **Details**: the firewall boot service starts as soon as it is installed, so the panel's service list no longer reports the firewall as down; lists in the English interface are separated with commas instead of Chinese punctuation.

## 2.5.0 · 2026-12-06

这一版把安全通知重新做了一遍：平时不打扰，只有真正危险的事才会马上推给你。网站遭到大规模攻击时，Berth 会先自己处理，再通知你；其余的事都汇总成定时报告。另外还加了 SEO 推送，文件管理也变得更顺手。

### 安全通知：只在真正危险时打扰你
- 不再因为单个可疑 IP 发通知。机房、VPN、爬虫这类访客只记录，不推送。
- 只有四类事会马上通知：网站遭到大规模攻击、敏感文件真的被下载、多次猜错密码后登录成功，以及在你关了自动封禁时出现的确定恶意来源。
- 遭到大规模 CC 或 DDoS 攻击时，自动收紧访问频率；网站接入了 Cloudflare 的，会同时打开「受攻击模式」让 Cloudflare 清洗流量，攻击过去后自动恢复。没有接入 Cloudflare 的网站，在设置里会说明只能靠 WAF 拦截。
- 访问量突然变多但还算不上攻击时，自动限流并记录，不发通知，在首页和报告里能看到。

### 定时安全报告
- 每天（也可以设成每 6、12 小时）通过 Telegram 发一份简短报告：有没有需要你处理的事、访问量和上期比、最忙的网站、扫描试探来自哪里、面板登录情况，并附上登录查看的链接。
- 报告不受免打扰时段和最低通知级别的限制，按时送到。
- 通知里的链接改用公网地址，在外面用手机也能直接打开。

### SEO 推送
- 网站新增「SEO」页面：自动生成 sitemap 和 llms.txt，内容有变化时推送给 IndexNow（Bing 等）、Google 和百度。
- 推送规则可以按网站或域名设置；连接 Google 账号后自动找到对应的资源，推送配额也替你管好。

### 文件管理更顺手
- 文件可以移动、复制到其他位置，压缩包可以解压到指定目录，上传也有了单独的窗口。

### 网站
- 新建网站时可以顺手建好数据库，建完直接显示连接信息。
- 默认的欢迎页、404 页和错误页支持多语言，自动跟随访客浏览器的语言，也能手动切换。

### 其他改进
- 「确认」可以分严格、标准、宽松三档，低风险操作不再每次都要确认。
- 安全规则页写清了整机防护「宽松、标准、严格」三档各自会做什么：什么时候自动封禁、什么时候提醒你。
- 首页的提醒可以关掉或收起。
- 修复了打开任务列表时偶尔出错的问题，以及服务器没有网卡或磁盘数据时首页出错的问题。

---

This release rebuilds security notifications: quiet day to day, and an immediate push only for what is truly dangerous. When a site comes under a large attack, Berth defends first and then tells you; everything else goes into a scheduled report. It also adds SEO submission and a handier file manager.

- **Notifications only when it matters**: no more pushes for single suspicious addresses; cloud, VPN and crawler visitors are recorded, not pushed. Immediate alerts are limited to large attacks, sensitive files actually downloaded, a successful sign-in after many failures, and confirmed malicious sources when automatic bans are off.
- **Automatic defense**: during a large CC or DDoS attack Berth tightens rate limits and, for sites on Cloudflare, turns on Under Attack mode, then stands down when it's over. Sites without Cloudflare are told that only the WAF can filter. Smaller surges are rate-limited and recorded without a push.
- **Scheduled security report**: a short Telegram report every day (or every 6/12 hours) covering anything that needs you, traffic against the previous period, the busiest sites, where probing came from and panel sign-ins, with a link to sign in. Reports ignore quiet hours, and links use the public address.
- **SEO**: a new SEO tab generates sitemap and llms.txt and submits changes to IndexNow, Google and Baidu, by site or domain.
- **Files**: move and copy, extract to a chosen folder, and a dedicated upload dialog.
- **Sites**: create a database together with a new site and see its connection details; default welcome, 404 and error pages follow the visitor's language.
- **Also**: the security rules page now explains what the relaxed, standard and strict whole-machine levels each do; strict / standard / relaxed confirmation levels, dismissible home reminders, and fixes for an occasional task-list error and a home-page error on servers without network or disk data.

## 2.4.0 · 2026-12-01

这一版有两件大事：安全引擎变得更包容，只封真正动手的人，不再误伤搜索引擎、AI 爬虫和普通的自动请求；新服务器从安装到第一次进面板顺利了很多，不会一装好就报错，引导也不会中途断掉。

### 安全：只封真正动手的人
- 只有间接迹象的来源，永远不会被自动封禁。间接迹象包括：在信誉库上、来自云机房、地区或客户端少见、被规则拦过。必须有实际的恶意行为才会封：多次触发 WAF、反复登录失败、扫端口、大量试探敏感路径。
- 只来过一两个请求的地址不处理。像全网普查这类扫描器只是路过，不再触发封禁和通知。
- 搜索引擎、AI 爬虫、社交预览和监控探针是正常访客，不会因为来自云机房或被规则拦过而扣分；只有它们真做坏事时才会被处理。
- 封禁分数线：标准档 85、严格档 70，在「安全 → 设置」里可以自己调；宽松档不自动封禁。
- 升级后会按新规则重新判断之前的自动封禁，不该封的自动解封。

### 新服务器装得更顺
- 网站入口改用 Berth 发布的现成镜像，下载后核对 SHA-256 再导入，一两分钟装好。不用再在本机编译十几分钟，小内存的机器也不会因为编译失败而装不上。
- 网站入口的镜像不会再去 Docker Hub 上找同名镜像，杜绝下载到别人冒名镜像的可能。
- 防火墙、镜像仓库这类第一次用到时才会启用的面板服务，在新服务器上显示「暂未启用」，安装中的显示「正在安装」，不再一装好就提示「面板服务没启动」。

### 安装向导和引导不再断
- 安装完设置了 .local 名字后，面板会自动换到这个名字打开，安全入口和登录都一起带过去，不会再被挡在外面。
- 点了「带我过一遍」，换到新名字后引导会接着进行。

---

Two big changes: the security engine is far more tolerant — it bans people who actually attack, not search engines, AI crawlers or ordinary automated requests — and a new server goes from install to the first panel visit without errors or a broken tour.

- **Only real attackers are banned**: circumstantial signs (a reputation list, a cloud network, an unusual country or client, rule refusals) never lead to a ban on their own; it takes repeated WAF blocks, failed sign-ins, a port scan or heavy probing. One or two requests are ignored. Search engines, AI crawlers, link previews and monitors lose no points for being in the cloud. Ban line 85 (standard) or 70 (strict), adjustable; earlier automatic bans are re-judged after the upgrade.
- **Smoother new installs**: the website entry uses a ready-made image from Berth's releases (SHA-256 checked) instead of compiling Caddy on the server, and is never looked up on Docker Hub. Services that start on first use show "not needed yet" instead of an error.
- **Installer and tour hold together**: moving to the panel's .local name carries the security entry and sign-in across, and the guided tour continues there.

## 2.3.1 · 2026-12-01

这一版把「你自己的账号」收拢到一个地方。从成员列表点自己，或者从左下角进「我的账户」，看到的是同一页；用 Telegram 登录的开关也放到了这里，不用再去通知设置里找。

### 我的账户，一页看全
- 新增「账号」卡片：用户名、角色、上次登录、创建时间一目了然，并写明哪些设置由管理员管、哪些在这里自己改。
- 在「成员」里点你自己，直接进「我的账户」，列表里标着「我」。管理员面板只用来管理别人，不会再出现在自己身上，也就不会误把自己停用或降级。

### 用 Telegram 登录，开关就在账户里
- 「我的账户」新增「用 Telegram 登录」，你连接的每个机器人各有一个开关。打开后，登录页填用户名，在机器人里点「是我」就能进；设了二次验证的照样要验证。
- 还没连接机器人时，卡片会带你去添加。手机丢了，在这里一键关掉。

---

This release gathers everything about your own account in one place. Clicking yourself under Members and opening My account now lead to the same page, and the Telegram sign-in switch lives there too.

- **My account, all in one page**: an Account card with your user name, role, last sign-in and creation date, and which settings an administrator manages. Clicking yourself under Members opens My account, marked "You"; the admin form is for managing others only.
- **Telegram sign-in switch on your account**: one switch per connected bot; enter your user name on the sign-in page and tap "It's me" in the bot (a second step still applies). With no bot yet, the card takes you to add one.

## 2.3.0 · 2026-12-01

这一版让你很多时候不用打开面板：在 Telegram 里就能看服务器、网站、应用、插件和容器的状态，重启、封禁、跑备份、批准操作，也能直接改通知设置。通知本身也细到了每一条，收哪些、什么时候收都由你定；每一次远程操作都留有记录，看得见也撤得回。

### 在 Telegram 里管服务器
- 机器人有命令菜单和按钮：服务器状态、正在发生的告警、等待批准的操作、网站、应用、插件、容器、封禁、备份。
- 能直接操作：重启、停止、启动容器和应用，看容器最近的日志，切换插件的运行方式，封禁和解封 IP，立即备份，批准或拒绝操作。
- 告警消息自带对应的按钮：容器停了可以直接重启，备份失败可以重试，可疑地址可以一键封禁，每条都能「1 小时内别再提醒」。
- 在机器人里也能改这个渠道收哪些通知、最低级别、免打扰时段，或者暂停几个小时。
- 按你账号的权限执行，需要审批的照样先等批准；停止、封禁会再确认一次；只认你绑定的那个聊天。
- 新的机器人第一次接通时会发来主菜单，点开就能用。

### 用 Telegram 登录
- 登录页填好用户名，点「用 Telegram 登录」，机器人会问「有人要登录，是你吗」，写明来自哪里、用的什么浏览器；点「是我」就进，点「不是我」就拒绝，两分钟不点自动作废。
- 账号设了二次验证的，确认后照样要验证；只用 Passkey 的账号不能这样登录。
- 要在通知渠道里打开「允许用这个机器人确认登录」才会生效；每一次允许或拒绝都记在渠道的操作记录里。

### 每个渠道都有自己的操作记录
- 通知渠道下面列出通过它做过的每一件事：时间、谁、改了什么、风险高低、能不能撤销，能撤销的可以直接撤销。
- 能在机器人里操作的渠道默认展开记录，并写明令牌泄露时该怎么做。

### 通知：渠道更多，订阅到每一条
- 渠道改成一排卡片，Telegram 排第一；新增 Gotify 和 Discord；企业微信、钉钉、飞书收在「更多」里。
- 添加 Telegram 时给机器人发一句 /start，点「自动获取」就填好 Chat ID。
- 每个渠道可以逐条选择收哪些通知，设最低级别（全部 / 重要以上 / 仅紧急）和免打扰时段。
- 新增「操作记录」类通知：面板、命令行或 AI 助手做的操作失败时告诉你，想知道每次改动的也可以打开。

### 更顺手的地方
- 首页快捷入口点「添加」会列出面板的所有页面，点一下就加，也能搜索；自定义网址放在最下面。
- 二次验证页写明你的账号能用哪些方式、为什么没有 6 位验证码框，Passkey 在当前浏览器用不了时告诉你怎么办；账号安全页列出已设置的二次验证。

---

This release often saves you opening the panel: you can even sign in by confirming in Telegram, and Telegram shows the status of servers, sites, apps, plugins and containers, restarts, bans, backs up and approves, and changes your notification settings. Notifications are chosen item by item, and every remote action is recorded and can be undone.

- **Run the server from Telegram**: a command menu and buttons for status, alerts, approvals, sites, apps, plugins, containers, bans and backups; restart, stop and start, recent logs, plugin run modes, ban and unban, back up now, approve or reject. Alerts carry the matching buttons and a "not for an hour". Settings and pauses can be changed in the bot. It acts with your account's permissions, keeps approvals, asks again before stopping or banning, and listens only to your chat.
- **Sign in with Telegram**: enter your user name and confirm "It's me" in your bot (where and which browser are shown); a second step still applies, Passkey-only accounts can't use it, and it works only where you switch it on.
- **A log for every channel**: what was done through it — when, by whom, what, how risky, and an undo button where possible; open by default for bots that can act.
- **More channels, item-by-item subscriptions**: channel cards with Telegram first, Gotify and Discord added; the Telegram Chat ID is found for you; per-channel items, minimum level and quiet hours; a new "changes" category tells you when something failed.
- **Smoother**: the home page's "Add" lists every panel page; the second sign-in step explains which methods your account has and what to do when Passkeys don't work in this browser.

## 2.2.0 · 2026-11-30

这一版我们把整个面板从头到尾按真实使用走了一遍，重点让各个功能连起来：用到一个功能时，它需要的另一个功能就在当下替你接上，不再让你自己去别的页面找。同时，应用商店的版本跟着官方走，插件和应用也能一眼看出是谁做的。

### 新建网站，一步步带着走
- 新建站点按顺序来：域名、转发给谁、外面怎么访问、证书，最后列出点「创建」后会做的所有事，一次确认。
- 「外面怎么访问」会看这台服务器已经有什么，替你推荐：域名在 Cloudflare 上就走隧道，不开端口；有 DDNS 就用 CNAME 指过去，家里换了 IP 也不用改；都没有就用 A 记录指向公网 IP，多块网卡、多条宽带时能选用哪一个。
- 需要路由器转发 443 时，配对了 Wharf 就顺手转好；没有隧道、没有 DDNS，也能在这里当场建。
- 内网名字（比如 nas.home.lan）会自动在 Wharf 上登记，家里的设备马上能打开。
- 证书跟着接入方式自动选；默认顺带加上可用性监控，打不开时通知你。
- 选容器时，每个容器只占一行，点开才看端口，最像网页的端口已经替你选好；数据库、缓存和面板自己的容器收在一边。

### 每个网站怎么对外，看得见、改得动
- 网站页新增「接入方式」：每个域名解析到了哪里、路由器有没有转发、证书用的是哪种，一目了然。
- 在直连、橙色云、隧道之间切换只要一步，DNS、隧道、路由器端口和网站设置一起改，随时可以撤销。
- Cloudflare 页、Wharf 页、域名页用同一套说法，都能点回网站去改。

### 用到什么，当场补上
- 装应用时，地址可以选内网名字或公网域名；文件夹可以直接浏览选择；没有备份目标时当场添加。装好后逐项告诉你每一步结果，失败的写明原因、可以单独重试。
- 容器版应用也放进了应用商店，一个地方找全部应用。
- 网站和容器应用的详情里，备份、可用性监控、访问规则、接入方式放在一起，各有一个按钮直接做。首页会提醒还没有监控的网站，一键全部加上。
- 新建备份任务时没有目标会先带你建目标；面板自身也能一键每天备份；缺少 docker compose 时当场安装。
- 空页面都给出下一步按钮，不再只有一句「还没有……」。

### 说人话，少打扰
- 报错说人话：连不上、密码不对、磁盘满、超时、域名解析不到这类问题，直接告诉你是什么原因、去哪里看，工具的原始输出收在「技术细节」里；后台任务失败时，提示、操作记录、备份历史和告警里都写明原因。
- 时间表写成「每天 03:30」，防火墙规则写成「允许 10.0.0.0/8 访问 7090/tcp」，动态里写「按计划」「防爆破」「风险评分 90」。
- 同一件事反复发生会合并成一条提醒，写清楚发生了几次。
- 已过期的域名说「已过期」，不再显示负数天数；不用的域名可以不再提醒。
- 浏览器用不了 Passkey 时会告诉你原因和办法；输错几次密码后登录成功，那几次失败不再算你可疑。
- 封禁、WAF、登录记录都在「安全」页；管理别的机器都在「服务器与互联」；切换页面时立即显示加载状态。

### 这些问题修好了
- 使用主机网络的容器不再把整台机器的端口和流量算成自己的。
- Wharf 页的路由器流量和权限名显示正常；虚拟机网速和图表显示正常。
- 删掉的应用不会再一直提醒「文件被修改」；删除虚拟机时一起清掉它的远程桌面连接。
- 代理的连接地址不再用走隧道的名字（隧道只转网页）；没有节点时代理自动停下。
- 打开「自动更新」时不会再立刻装一次更新，而是等到你设定的时间。
- 有一版 MariaDB 安装包升级后数据库会起不来，连带备份失败；Berth 装的 MariaDB 遇到这种情况会自动修好并重新启动。

### 应用版本跟着官方走
- Berth 每天检查商店里每个应用的官方发布渠道，发现新版本后核对官方文件的校验和，再由 Berth 签名发布应用目录；面板默认每 6 小时取一次，只认 Berth 的签名。
- 装了的应用有新版本时提示并通知你，一键更新；启动不了会自动换回旧版。运行中的容器也会在后台检查镜像更新。

### 一眼看出谁做的
- 插件和第三方应用分 Berth 官方、认证开发者、开发者签名、未签名四种；用 Berth 名字却没有 Berth 签名的直接拒绝。
- 开发者用 `berth plugin pack --key --cert` 打包插件，用 `berth trust sign-app` 给应用签名；第三方应用可在商店设置里添加，未签名的只能在开发者模式下添加。

---

We walked through the whole panel the way people really use it and joined the pieces up: when one feature needs another, it is set up right there instead of on another page. The store also follows official releases, and you can tell who made every plugin and app.

- **New sites, step by step**: name, target, how it is reached, certificate, then one list of everything that will happen. The way in is recommended from what the server already has — Cloudflare Tunnel (no open ports), a CNAME to a DDNS name, or an A record to the public IP (choose which line) — with the router port, tunnel, DDNS name and local name registration done on the spot. Containers are one line each, with the web port picked for you.
- **See and switch how a site is reached**: a new Access section shows what each name resolves to and whether the router forwards 443, and moves a site between direct, proxied and tunnel in one undoable change.
- **What you need, where you are**: app installs choose a local name or public domain, browse for folders, add a backup destination inline and report each follow-up step; container apps joined the store; every site and container app shows backup, uptime, access rules and reach with one action each; empty pages always offer the next step.
- **Plain words, less noise**: errors say what went wrong and where to look, with the raw tool output under "technical details", and failed background tasks show their reason everywhere; schedules, firewall rules and activity read as sentences; repeated alerts merge; expired domains say so; passkey problems are explained; bans, WAF and sign-ins live on the Security page.
- **Fixed**: host-network containers no longer claim the whole machine's ports and traffic; Wharf router stats, VM rates and charts display correctly; deleted apps stop raising file alerts; proxy links avoid tunnel-only names; turning on automatic updates no longer installs updates on the spot; a MariaDB package that could not start after upgrading is repaired automatically.
- **Versions follow the official releases** with a catalog signed by Berth and one-click updates that roll back on failure; **who made it** is shown for every plugin and third-party app, and Berth's name cannot be borrowed.

## 2.1.0 · 2026-11-29

这一版我们对安全做了一次全面加强。以前只有网站能看到访客，现在网站、应用和面板本身的每一位来访者都看得清：从哪里来、用什么客户端、做了什么。来者不善时，Berth 会主动挡住并告诉你。像密码管理器这样的私密应用，可以只让你自己的设备连进来。

### 看清每一位来访者
- 每个来访地址都有一份档案，写明它来自哪个地区、是不是云机房、用的什么客户端、访问了哪些网站和应用。如果它扫描过敏感路径、反复登录失败、触发过 WAF 或扫过端口，档案里也都有记录。
- 每个来源都有一个可疑程度评分，每一分都写清原因，一眼就知道为什么被盯上。
- 「安全」页面汇总了请求、拒绝、新来源和可疑来源。来源、告警、封禁都能按今天、7 天、30 天或任意时间段查看。

### 坏人自动挡在门外
- 内置公开的攻击者名单：Spamhaus DROP、FireHOL Level 1、abuse.ch。每天自动更新，名单上的网段在所有服务器上直接拒绝。只下载，不上传你的任何数据。
- 明确恶意的来源自动封禁，再来一次封得更久。
- 遇到大规模攻击时，Berth 会像云厂商的清洗服务一样自己察觉，然后自动收紧防护。可以只放行熟悉的来源，经 Cloudflare 的网站还能自动打开「被攻击模式」。攻击结束后自动恢复。

### 该知道的事，第一时间知道
- 可疑来源出现时立刻通知你，通知里可以一键封禁，或者标为「认识的」。
- 密码管理器这类私密应用，只要来了陌生访客就立刻通知。
- 其余的新访客汇总进每日安全报告。报告可以按天、按周或每隔几小时发送，也能随时为任意时间段生成一份。
- 可以设免打扰时段，期间的通知第二天早上合并成一条。

### 规则更灵活，也不会把自己锁在外面
- 规则分三层：整台机器、标签（一组网站或应用）、单个对象。每一层只会更严，不会在不知不觉中放松。真要对某个网站放宽，就加一条醒目的「例外」。
- 能设的规则包括：只允许某些地区、内网或固定地址访问；只认某些客户端；拒绝扫描器、脚本和 AI 爬虫；某个路径只对内网开放；限速；WAF 和自定义拦截规则。
- 保存规则前，会用过去 7 天的真实访问预演一遍，告诉你会挡住多少人。会让人完全进不来的组合不让保存，会挡到你自己的需要确认，面板也不会把你当前的地址关在外面。
- Berth 会先观察一段时间，学会每个网站平时的访问习惯，再给出建议规则，你点「采纳」才生效。

### 密码管理器有了三道锁
- 只认 Bitwarden 官方客户端，只允许你选的地区，管理后台只对内网开放，登录失败太多次会自动封禁。
- 安装时就能设好，默认只允许你平时所在的地区。

### 开箱即用的预设
- 整台机器可选宽松、标准、严格三档。
- 网站和应用可选公开网站、个人站点、私密应用、内部服务、密码管理器、媒体服务器。
- 遇到攻击时可以只通知、自动收紧，或者收紧并打开 Cloudflare 防护。
- 预设展开后就是普通规则，可以继续修改，也可以一键撤销。

### 其他改进
- 首页新增「安全」小组件；网站和应用页面新增防护卡片。
- 端口列表会标出绕过网站入口、直接暴露在外的容器端口，提醒你把它收进入口。
- 界面里的示例名字换成了通用的写法。

---

This release is a broad security upgrade. You can now see who visits every site, app and the panel itself; Berth keeps bad visitors out on its own and tells you when something needs a look. Private apps such as a password manager can be limited to your own devices.

- **See every visitor**: a profile per address with an explained suspicion score; sources, alerts and bans for any time range.
- **Bad actors kept out automatically**: public attacker lists (Spamhaus DROP, FireHOL Level 1, abuse.ch, download only), escalating automatic bans, and attack detection that tightens protection — optionally Cloudflare's under-attack mode — and relaxes again afterwards.
- **Told at the right time**: immediate alerts for suspicious sources and strangers on private apps, daily or custom reports, quiet hours.
- **Flexible rules without locking yourself out**: machine, tag and object layers that only tighten, named exceptions, a preview against the last 7 days, and suggestions learned from normal traffic.
- **Three locks for the password manager**: official Bitwarden apps only, chosen countries only, admin page on the LAN only, bans after failed sign-ins.
- **Presets** for the machine, for each kind of site or app, and for attacks.

## 2.0.0 · 2026-11-29

**应用商店、容器、资源监视器、插件休眠、全屏安装器**
- **应用商店换成我们自己的原生应用**：
  - 应用直接装在系统上，但每个关在自己的沙箱里：独立用户、系统只读、只能写自己的目录和你授权的文件夹、只能监听自己的端口；
  - 文件夹路径里外一致，不用映射；端口随时能改，绑定的网站跟着改；
  - 只用官方发布的安装包，校验和写死；
  - 安装向导：这是什么（版本、来源）、需要什么权限、地址、要不要备份（密码管理器这类会醒目提示）、确认；
  - 卸载向导：默认保留数据、可撤销；删除数据要输入名字；
  - 第一个应用：Vaultwarden（密码管理器），带管理后台令牌、导入入口。
- **「应用与容器」改名「容器」**，容器模板移到「容器 → 模板」。
- **面板服务归成一张卡片**：面板、代理程序、防火墙规则、网站入口、镜像仓库是面板服务，不能停止或删除，可以重启；Xray、Cloudflare 隧道、远程桌面网关是面板扩展，可以停。
- **资源监视器**：内存、CPU 按面板服务、面板扩展、插件、我的应用、网站和项目、虚拟机、系统分组，每一行写明作用和能不能停；首页加一条按用途分色的内存条。
- **首页可以自己摆**：像 iOS 桌面的小组件——要处理的事、快捷入口、负载圆环、网站报告（每个网站 24 小时访客和走势）、今日流量、健康、总览、应用、这台服务器、内存去向、网站卡片、AI；「编辑首页」里加、删、拖动换位置、改大小，按账号保存在服务器上，换浏览器也一样。默认不再铺满网站卡片。
- **星标收藏**：页面标题旁的星标把页面（也可以是某个文件夹）收进首页的快捷入口；也能自己加网址或面板路径，像浏览器开始页。
- **底部栏加高**：圆环显示 CPU、内存、磁盘，实时网速；任务、待批准、Wharf、备份、面板服务都是可点的小标签。
- **插件不用就休眠**：默认空闲 15 分钟后休眠，打开页面自动唤醒；每个插件可以设成休眠 / 一直运行 / 停用。
- **全屏网页安装器**：命令行只给内网 / 公网 / IPv6 一次性地址；开屏动画后十几步走完：语言、地区、硬件、管理员、网络、访问方式（含 Cloudflare）、名字、账号安全、个性化、其他账号、存储、扩展、AI 助手（含「完全批准」的红色警告）、准备就绪、功能介绍和引导、完成页。
- **第二个原生应用 Jellyfin**：官方 ARM 包和官方 ffmpeg，媒体库文件夹只读授权，只在本机监听。Home Assistant 和 Nextcloud 在商店里说明原因后用官方容器版。
- **按标签备份**：应用页显示用户数据、配置有没有备份，一键建备份；建备份计划时按「应用 · 用户数据」勾选。
- **文件管理器**：
  - 权限用人话设置，所有者和组从列表选，应用到子目录时文件夹和文件分开设，系统文件夹有保护；
  - 应用的文件夹和授权给应用的文件夹都标出来；
  - 每个文件夹的「连接」面板：网络硬盘（SMB，Mac 访达、Windows、手机、Time Machine，只对局域网）、WebDAV、SFTP、分享链接、收件链接。
- **分享链接**：下载页或直链（断点续传、多线程），复制 curl / wget / aria2 命令、二维码、BT 种子；永久有效、限速、只用内网地址、下载通知；收件链接；新的「分享」页统计下载次数、过期情况和每个下载者（地址、国家、客户端、用时、是否干净）。
- **服务器下载器**：网址、磁力、种子、迅雷链接，下完自动改归属和权限、可解压、查毒。
  - 像资源管理器一样的导航：后退、前进、上一级、刷新；点路径栏直接输入路径跳转；
  - 搜索可选「当前文件夹」或「整台服务器」；
  - 在线编辑器加了工具栏：查找替换、跳到行、自动换行、字号、语法、全屏，⌘S 保存不关闭。
- **左侧菜单**：分组可折叠，边缘可拖动、拖窄变图标栏，边缘有收起按钮，⌘B 切换。
- **其他**：资源监视器逐台列出虚拟机；可选主题色；设置页重新加载不再清掉正在改的内容；引导会带着用户动手做一次改动。

---

- The store is now Berth's own native apps: sandboxed, real folder paths, ports that change any time, official downloads with fixed checksums, install and uninstall wizards; first app: Vaultwarden.
- "Apps & containers" is now "Containers"; container templates live under Containers → Templates.
- Panel services are one card; they cannot be stopped or removed but can be restarted. Extensions can stop.
- The home page is widgets you arrange (add, remove, reorder, resize), with starred pages and your own links; saved per account.
- File manager: back / forward / up, type a path, search this folder or the whole server, a richer editor.
- Resource monitor, a memory bar by use, and a taller live status bar.
- Plugins sleep when idle and wake for their page.
- A full-screen web installer replaces the setup page and the welcome wizard.

## 1.6.6 · 2026-11-24

**经隧道访问的判断更严格**
- 隧道名字上关掉安全入口时，只有真正经 cloudflared 进来的访问才免安全入口。cloudflared 在网站入口自己的 Docker 网络里，以前只看来源是不是内网地址，局域网里的设备直接把隧道名字发到 443 也会被当成「经隧道来」；现在只认那个网络。
- 开邮箱验证时，先建面板接口的放行规则，再建邮箱验证，中间不会有一刻把 Wharf 和互联面板挡在外面；邮箱验证建失败时，放行规则一起撤回。

---

- With the security entry off on the tunnel name, only requests from cloudflared's own network (the edge's Docker network) skip it; a LAN device sending the tunnel's name straight to 443 no longer does.
- The bypass for the panel APIs is created before the Access app (no moment where peers are locked out) and removed again if the Access app fails.

## 1.6.5 · 2026-11-24

**开了邮箱验证（Cloudflare Access），面板之间照样能连**
- 经 Cloudflare 隧道开放面板并勾选邮箱验证时，面板会同时建一条放行规则，只放行机器之间调用的接口：Wharf、互联的面板、远程主机加入和连接、部署钩子、迁移、订阅链接、状态页、CA 证书下载。这些接口本来就各自校验签名或一次性码。人打开面板仍然要先过邮箱验证。
- 用 1.6.3 / 1.6.4 开过邮箱验证的面板，升级后会自动补上这条放行规则。
- 对方的公网名字开了 Access、但没放行接口时，会明确说是 Cloudflare Access 挡住了，不再只报「连不上」。把 Wharf 改为公网互联前会先试一次，被挡住就不切换。

---

- With Cloudflare Access on the panel's tunnel name, a second Access app lets the machine endpoints through (Wharf, linked panels, remote hosts, hooks, migration, subscriptions, status pages, the CA download); people still get the email check. Panels published with Access by 1.6.3/1.6.4 get it added after the upgrade.
- A peer whose public name is behind Access without such a bypass is reported as such instead of "unreachable"; switching the Wharf link to the internet checks this first.

## 1.6.4 · 2026-11-24

**经隧道 / 公网名字登录：Passkey 跟着名字走，不再卡在「还差一步」**
- **修复**：面板经 Cloudflare 隧道开放后，在公网名字（如 `berth.你的域名`）上用密码登录，会要求用 Passkey 做二步验证。可是 Passkey 只在 `mini.lan` 上，这个名字上用不了，于是登录卡住。现在只算当前名字上能用的 Passkey：这个名字上还没有时，先用密码登录，登录后马上提示「在这里添加 Passkey」。
- **开放之后马上提醒**：隧道开放后，设置页的隧道卡片会说明「`berth.你的域名` 上还没有你的 Passkey」，一个按钮带着登录状态过去，直接停在添加 Passkey。
- 账号自己选了「密码 + 二步验证」、但这个名字上没有可用的验证方式时，登录会明确说 Passkey 在哪个地址、怎么补上，不再只显示没法完成的一步。

---

- Passkeys belong to a name: on a name where the account has none (e.g. the tunnel name), the forced second step no longer asks for a Passkey that cannot work there; sign in with the password and the panel asks you to add one on that name.
- After publishing through the tunnel, the card offers to add a Passkey on the public name (opened signed in).
- An account that requires two steps itself is told where its Passkeys are when this name has none.

## 1.6.3 · 2026-11-24

**Cloudflare 隧道：在设置页一步开放面板**
- 「设置 → 访问 → 公网访问」选 **Cloudflare 隧道** 时，下面直接展开要做的事，不用再去别的页面：
  - 还没有 Cloudflare 账号：说明怎么做，「连接 Cloudflare」就在这里，粘贴令牌即可；
  - 令牌失效、看不到域名或缺少 Tunnel 权限：直接说缺什么，旁边就是「更换令牌」；
  - 令牌可用：选一个名字（如 `panel.你的域名`），点「通过隧道开放面板」，面板会创建隧道（已有就共用）、添加 DNS 记录和隧道路由，并把面板的公网名字设成它。不开放任何端口，证书用 DNS 验证申请。
- **打开前先验证邮箱（Cloudflare Access）**：默认勾选，只有你填的邮箱收到验证码后才能看到面板，别人连登录页都看不到。令牌没有 Access 权限时会说明并提示更换。
- **隧道上的安全入口可以选**：默认仍然要带安全入口；也可以不勾，不勾又不验证邮箱时会明确提示风险。
- 经隧道打开时，和公网直连一样每个账号都要二步验证；停止开放或撤销这次改动会删掉 DNS 记录、路由和 Access。
- **安全入口可以关掉，但要确认两次**：清空安全入口保存时，先弹出说明风险的确认框，要勾选「我了解风险」才能继续。开启公网访问时没有安全入口，也不再直接挡住，而是同样提醒并确认。

---

- Settings → Access: choosing Cloudflare Tunnel now does it in place — connect a Cloudflare account there, see what a token lacks, or pick `panel.your-domain` and publish the panel through the tunnel in one change (tunnel, DNS record, route, public name; certificate by DNS validation; no port opened).
- Cloudflare Access (an email code before the panel shows) is ticked by default; the security entry on the tunnel name is optional (on by default), with a warning when both are off. Two-step verification is required through the tunnel, as for public access.
- The security entry can be turned off, after a confirmation that spells out the risk; public access without an entry asks the same way instead of refusing.

## 1.6.2 · 2026-11-23

**和路由器绑定，从头到尾都说清楚**
- **Wharf 页直接内网发现**：左侧「Wharf 码头」的第 2 步会自己在网关上找路由器的 Wharf（优先用 `wharf.lan`），找到就能在这里「申请绑定」，不用再绕到「面板互联」。手动填地址配对收在下面，需要时展开。
- **换名字之前先告诉你**：配对前明确写着「配对后，面板改用 `mini.lan` 打开」，默认勾选（推荐），也可以不改。你的 Passkey 在旧名字上时，会提前说明之后要在新名字上再添加一次。
- **配对完一步步带你迁移**：
  - 马上弹出说明：新地址是什么、Passkey 跟着名字走、旧地址还能用；
  - 一个按钮带着登录状态去新地址，直接停在「添加 Passkey」。
- **旧地址不再把你挡在外面**：
  - Passkey 还在旧地址上时，登录前不会把你跳走，先在旧地址用 Passkey 登录，登录后再带你去新地址；
  - 新地址的登录页如果还没有你的 Passkey，会给出「回到旧地址用 Passkey 登录」。
- **不再只给一个 404**：在局域网里用面板自己的名字打开、但没带安全入口时，会显示一页说明：
  - 面板的新地址；
  - 要用安全入口打开；
  - 忘了安全入口或密码时，在服务器上运行 `sudo berth admin`。

  页面不会透露安全入口本身；公网来的访问照旧只回 404。

---

- The Wharf page finds the router's Wharf by itself and binds it there (pairing by address folded below).
- Before pairing it says the panel will move to host.lan (on by default, can be kept off).
- Afterwards a dialog walks you over: the new address, Passkeys belong to a name, go there signed in and add one.
- The old name lets you sign in with your existing Passkey first and then takes you over; the new name's login page links back when it has no Passkey yet.
- On the LAN, the panel's own name without the security entry shows an explanation instead of a bare 404 (never the entry itself).

## 1.6.1 · 2026-11-23

**修复：用 `https://mini.local`（不带端口）打开面板，进了安全入口马上跳到 404**
- 原因：经网站入口转给面板时，面板看到的地址是入口内部用的名字，不是你打开的 `mini.local`。于是面板以为你不在主名字上，把你送去一个跳转链接；跳转链接又因为同样的原因认不出来，就显示了 404。
- 现在入口会把你打开的名字原样转给面板：不再乱跳，Passkey 也认得这个名字。
- 页面这边也加了保护：已经在主名字上时，绝不再跳。
- 升级后入口会自动重新加载，不用做什么。

---

- Fix: opening the panel at https://mini.local (no port) bounced to a 404 right after the security entry. The edge now passes the browser's host name to the panel (also what Passkey checks), and the page never moves when it is already on the main name.

## 1.6.0 · 2026-11-23

**一个面板，一个名字，不用记 IP 和端口**
- 面板直接用名字打开，不带端口：例如 `https://mini.local`；和路由器的 Wharf 配对后，换成 `https://mini.lan`。
  - 网站入口（443 端口）按名字把面板的名字转给面板，其他名字照旧给网站。
  - 证书用面板自己的本地证书，设备信任一次就好。
  - 原来的「IP + 端口」保留作后备地址。
- **只认一个名字**：用 IP 或别的名字打开时，只要这台设备打得开面板的名字，就会自动换过去，并带着安全入口和登录状态。这样从哪里进来都落在同一个名字上，Passkey（指纹 / 面容登录）就一直能用。
  - 这台设备暂时打不开时，页面顶部会说明，并给出「让这台设备能用」的步骤。
- **配对了能登记名字的 Wharf**：面板会自动改用 `主机名.lan`，家里所有设备都能找到它，包括不支持 `.local` 的设备。
  - 改名后页面顶部会提醒：Passkey 跟着名字走，需要在新名字上再添加一次。
- **安装向导**：「内网域名」一步标为「推荐」，跳过按钮改成次要样式。
- **设置 → 访问地址**：一张卡片列出内网地址、公网地址和后备地址，并标明这台设备能不能打开。

**内网互联 / 公网互联：二选一，分得清清楚楚**
- 和 Wharf 配对、生成面板之间的配对码时，先回答「两台在同一个局域网吗？」：
  - **内网互联**：两边用内网名字；
  - **公网互联**：两边用公网名字。
  - 选定后，这条连接只用这一对名字，连不上也不会悄悄换成另一种。
- 用 IP 配对的 Wharf，如果 `wharf.lan` 就是同一台路由器，会改成用名字记住。
- Wharf 页顶部同时显示对方的内网名字和公网名字，可以「改为公网互联 / 改为内网互联」，不用重新配对。
- **打开 Wharf 时判断你在家还是在外**：
  - 用内网打开的 Berth，打开 Wharf 的内网名字；
  - 用公网打开的 Berth，先试一下内网通不通；
  - 没把握时，让你选「打开内网」还是「打开公网」，可以记住这台设备的选择。
  - 都是免登录跳过去，从 Wharf 打开 Berth 也一样。

**Berth 里的 Wharf 页：图形化，直接看路由器的统计**（需要 Wharf 0.25，配对时勾选「查看统计」）
- **总览**：
  - 四个数字：在线设备、今日流量、外网访客、拦截；
  - 24 小时外网流量图；
  - 流量最多的设备、访客来自哪些国家；
  - 这台服务器在路由器上的分流、映射和封禁。
- 另外几个标签页：
  - **流量**：下载 / 上传曲线，按设备、按服务排行；
  - **流向世界**：家里在和哪些国家通信；
  - **设备**：在家 / 离开，点开看这台设备的流量；
  - **访问记录**：可以一键在服务器上封禁；
  - **DNS**：请求、拦截和拦截最多的域名；
  - **联动设置**：原来的设置收进这里。
- 每个数字、每一行都能点进去；每块都有「在 Wharf 中打开」，会落在 Wharf 同一页、同样的筛选上。

**修复**
- 网站入口：上传的证书以前会被用到所有网站上，现在只给它自己的网站。
- 从 Wharf 免登录进入 Berth 时，设了安全入口的面板会显示 404。
- Wharf 回复「对接过期」「签名过期」时，不会再退回带令牌的旧签名。

---

- **One name per panel, no port**:
  - `https://mini.local` (or `https://mini.lan` once paired with Wharf) opens the panel through the site entry on 443, on the panel's own certificate.
  - Any other address moves to that name, keeping the entry and the sign-in, so Passkeys keep working.
  - Settings → Where the panel opens shows the LAN, public and fallback addresses; the setup wizard recommends the local name.
- **LAN or internet links**:
  - Pairing with Wharf or another panel asks which; the link uses that pair of names only and can be switched without pairing again.
  - Opening the other side checks whether you are at home and asks when unsure.
- **Wharf page with charts** (Wharf 0.25, scope Statistics): overview tiles, 24 h traffic, busiest devices, visitor countries, traffic, world, devices, access log, DNS. Everything clicks through, and each panel opens the same page in Wharf.
- Fixes:
  - an uploaded certificate was served for every site;
  - the Wharf sign-in link failed behind a security entry;
  - Berth no longer falls back to sending the token on expired-link errors.

## 1.5.1 · 2026-11-23

**修复：和真实的 Wharf 路由器面板对接时的几处格式问题**
- **在内网发现里申请绑定 Wharf**：Wharf 点「允许」后，Berth 只显示「wharf.error」，配对没有完成。原因是交换令牌时字段名和 Wharf 的不一致。手动填地址配对也受影响。现在两种方式都能完成配对。出错时也会显示翻译好的原因和 Wharf 的原话，不再显示代号。
- **路由器视角**：设备列表、DDNS 列表和端口占用检查读不出 Wharf 的数据；「用 Wharf 的公网 IP 更新 DDNS」也取不到地址。现在都能正常显示和使用。
- **封禁同步**：
  - 同步到 Wharf 的封禁现在能正常记住，解封时会一起撤回；以前自动封禁还会被反复重发。
  - 在 Wharf 里撤销一条 Berth 同步过去的封禁后，Berth 现在也会更新。
  - IPv6 封禁不再推给 Wharf，因为 Wharf 只能封禁 IPv4 地址。
- **其他**：Berth 建的端口映射在 Wharf 里显示站点名；Wharf 发来的紧急告警按「紧急」处理。

---

- Fix: pairing with a real Wharf from LAN discovery (and by address) failed after Wharf allowed it; errors now read in words.
- Fix: the router view (devices, DDNS, port checks) and the DDNS "Wharf's public IP" source read Wharf's list format.
- Fix: bans synced to Wharf are remembered and withdrawn, carry Berth's own number, and IPv6 bans stay on the server; Wharf's urgent alerts count as critical.

## 1.5.0 · 2026-11-23

**内网发现：像连蓝牙一样绑定**
- 「面板互联」页新增「内网发现」：扫描本机所在的局域网，列出开放了发现的 Berth 面板，以及路由器上的 Wharf（按证书认出）。
- **绑定另一台 Berth 面板**：
  - 对方点「让别人发现我」，开放 10 分钟。默认关闭，只回答局域网里的请求。
  - 这边点「申请管理它」，对方页面顶部会弹出申请。对方点「查看并允许」，选好交出哪些服务器，就完成了，这边自动确认。
- **绑定路由器的 Wharf**（需要 Wharf 0.24.0 及以上）：
  - 先在 Wharf 的「Berth 服务器面板」页点「允许 Berth 申请绑定（10 分钟）」，再在 Berth 里点「申请绑定」。
  - 两边会显示同一个 6 位校验码，一样再在 Wharf 里点「允许」。Berth 会自动完成配对，不用来回跳转页面。
  - 校验码由两边各自算出：中间要是有人换了证书，两边的数字就对不上，Berth 会直接停止申请。
- 跨网的情况仍然用配对码（面板之间）或填地址配对（Wharf）。

**本地域名与 Passkey**
- Passkey（指纹 / 面容登录）不能在 IP 地址上用。新增引导，四步设好：
  1. **起个名字**：默认用「主机名.local」，也可以自己取。
  2. **让设备找得到它**：`.local` 名字由服务器在局域网里广播（mDNS），需要时自动装好 avahi 并放行防火墙，执行前先给你预览。
  3. **让这台设备信任面板证书**：按 Mac、iPhone / iPad、Windows、安卓、Linux 分别给出步骤，Firefox 单独说明。
  4. **检查后用新名字打开**：检查通过后，直接带着安全入口用新名字打开面板。
- 已和 Wharf 配对时，可以直接选「主机名.lan」：保存时会自动在路由器上登记，局域网里所有设备都能解析这个名字，包括不支持 `.local` 的设备。换名字或清空时，路由器上的旧记录会一起删掉；解除配对时，路由器会把这些记录清理掉。
- 新装面板的欢迎向导里多了可以跳过的一步「本地域名」；在「设置」和 Passkey 卡片里也能随时打开这个引导。
- 名字会签进面板证书。这项设置可以预览，也可以撤销。

**Wharf 对接升级（协议 v2，配合 Wharf 0.24.0）**
- **签名不带令牌**：两边都升级后，请求里只带令牌的标识，令牌本身不再出现在网上。即使经 Cloudflare 等代理，代理也看不到它。自动切换，不用重新配对；Wharf 页会显示「签名不带令牌」。
- **配对更稳**：
  - Berth 把自己的多个地址一起交给 Wharf，内网地址优先。Wharf 连不上其中一个时，会自动换下一个。
  - 配对结束后的回跳由 Berth 自己完成，不再依赖浏览器里的登录状态，也不需要再输入安全入口。
- **补齐 Wharf 会调用的接口**：
  - 互联状态测速（ping）；
  - 令牌轮换；
  - Wharf 收窄权限或改主机后同步过来；
  - 在 Wharf 里撤销封禁后同步过来；
  - Wharf 设备页里的「Berth」标签页（这台主机的网站和容器）；
  - DDNS 列表。
- **修复**：
  - 在 Berth 里解除和 Wharf 的配对时，Wharf 那边没有收到通知；
  - 用公网域名配对 Wharf 时，说明里让人比对对不上的指纹。

**其他**
- 公开仓库只发布图标、截图和插件开发指南，开发中的方案和交接文档不再公开。

---

- **LAN discovery**, Bluetooth-style:
  - Find Berth panels that opened discovery (10 minutes, LAN only) and the router's Wharf.
  - Ask to manage a panel; it allows at the top of its page.
  - Ask Wharf (0.24.0+) to pair: both show the same six-digit check code, and Berth finishes the pairing on its own once Wharf's admin allows.
- **Local name and Passkey guide**:
  - pick a name: `hostname.local` via mDNS (avahi installed and the firewall opened when needed), or `hostname.lan` registered on the router through Wharf;
  - trust the panel certificate, with steps for each OS;
  - check the name, then open the panel by it.
  - Available in the setup wizard and in Settings.
- **Wharf protocol v2**:
  - Requests are signed with a key id, so the token never travels.
  - Berth hands Wharf several addresses, LAN first.
  - The pairing callback is finished server-side.
  - Berth now serves ping, rotate, events, hosts and DDNS for Wharf.
  - Fix: unpairing from Berth now tells Wharf.

## 1.4.0 · 2026-11-23

**面板互联：两台都装了 Berth 面板的服务器，交给一个主面板统一管理**
- 侧栏新增「面板互联」，并排说明两种绑定方式：对方没装面板，用「添加主机」装 agent；对方已经装了面板，用「面板互联」。
- 配对码 + 两边确认：
  - 主面板生成配对码，先确认对方用哪些地址连过来（内网、公网域名、Tailscale 都行）；也可以发一个链接，在对方面板上打开直接落到确认页。
  - 对方看到谁要管、勾选交出哪些服务器、对方能做什么，以及一个 6 位校验码。
  - 主面板确认前看到同一个校验码，一样再确认。两边都要再验证一次身份。
- 生效后，对方的服务器在主机菜单里单独成一组（例如 `local@家里mini`），网站、容器、虚拟机、画面、终端、文件等页面都能直接用，变更可撤销。
- **安全**：
  - 互联密钥由两边各自算出（X25519），不在网上传；之后每个请求都签名，不能冒充、不能重放。
  - 主面板在对方那边只是管理员，只能动交出去的服务器，碰不到对方的账号、令牌和设置。
  - 每一步都记进对方面板的审计，写明是谁做的。
  - 对方随时可以断开，立即生效；一个面板同时只能交给一个主面板。

**内网互联与公网互联（面板之间、面板与 Wharf 都适用）**
- **证书两种都认**：直连时认对方面板自己的证书；经公网域名、反代、Cloudflare 或 Let's Encrypt 时，认对这个域名有效的公网证书，续期不会断。修复：用公网域名绑定 Wharf 时证书对不上。
- **地址**：内网优先、公网兜底，记住上次能用的那个。
- **显示**：
  - 内网只显示一个小标签「内网互联」；Tailscale 显示「Tailscale 互联（加密）」；
  - 公网显示「公网互联」，并注明直连（端到端加密）还是经 Cloudflare 等代理（会提示加密在代理处解开）；
  - 都显示延迟与抖动、对方 IP，公网时显示国家。

**虚拟机与终端**
- 新建时选「局域网独立 IP」一步完成：只有一次确认，网卡在第一次开机前接好；确认后「新建」窗口立即关掉，进度看任务日志。弹窗遮罩加深并轻微虚化，叠在一起时层次清楚。
- 修复：虚拟机里装了 Docker 时，地址显示成 docker0 的 172.17.0.1。现在显示它真正的局域网地址。
- 终端可以在新标签页打开（工具栏里勾一次，各处的「终端」按钮都跟着）；页面下方的会话可以「在新标签页继续」，是同一个会话，不用重新登录。
- 左上角主机菜单里加「添加主机」「面板互联」「管理主机」。
- 修复：已经装了 Berth 面板的服务器，运行「添加主机」的加入命令会被另一个面板抢走 agent。现在会停下来说明原因，什么也不改。

---

- **Linked panels**: hand the servers of one Berth panel to a main panel. Link code, check code and confirmation on both sides; the link key is never sent and every request is signed. The main panel acts as an admin on the handed-over servers only (no accounts, tokens or settings), audited on both sides; either side can unlink at once.
- LAN and internet links, for panels and Wharf alike:
  - the panel's own certificate or a valid public one (reverse proxy, Cloudflare, Let's Encrypt);
  - LAN / Tailscale / internet tags, direct or through a CDN;
  - latency, address and country.
  - Fix: pairing Wharf by its public name.
- New VMs on the LAN in one step; VMs running Docker show their real address.
- Terminals open in a new tab, and a session at the bottom can move to a tab and continue.
- The host menu offers adding a host and linking a panel.
- Fix: the add-host command no longer takes over a server that runs its own panel.

## 1.3.0 · 2026-11-22

**虚拟机「画面」：像 VMware / PVE 的控制台，开在单独的窗口里**
- 能看到虚拟机的屏幕：固件、开机过程、登录界面、网络没起来时的报错，全都看得到。虚拟机重启或开机时画面自动重连。
- 默认只看：鼠标划过不会被抓走；点一下画面才把键盘和鼠标交给虚拟机，点画面外面就交还，顶栏标明当前是「只看」还是「在操作」。
- 顶栏：Ctrl+Alt+Del、截图、画中画（浮在所有窗口上面，一边看一边干别的；Chrome / Edge）、全屏、断开 / 重连。
- 右侧工具栏：
  - 虚拟机状态、地址、规格、内存占用、已运行时长，重启 / 关机 / 强制关机。
  - 登录：「键入 root」「键入密码」，密码直接输进虚拟机，屏幕上不显示。
  - 常用按键（Ctrl+C / D / Z / L、Esc、Tab、↑）和 Ctrl+Alt+F1–F6 切换文字控制台。
  - 命令库（和终端同一个，「插入」或「运行」）；任意文字一个键一个键地输进去，登录界面和控制台也能用。
- PVE 的虚拟机和容器也用这个窗口：电源按 PVE 的接口操作，浏览器不用登录 PVE，也不用信任它的证书。
- 之前建的虚拟机点「启用画面」（会关机再开机一次）。ARM 上 Incus 的串口控制台本来就用不了，已去掉。

**虚拟机网络与登录**
- 修复：虚拟机改成「局域网独立 IP」后一直「等待路由器分配」、终端打不开。其实路由器早就分了地址，是虚拟机里的 SELinux 拦住了 incus-agent，面板读不到。新建的虚拟机自带开机自检，SELinux 一开就自动放行；已经这样的，详情和画面里都有一键修复。
- 地址后标注「NAT 内部」或「局域网」，10.x 的内部地址不会再看着像出错；读不到地址时直接说明并给出 MAC。
- 新建时可选 root 的登录方式：勾选账号里的公钥、另外粘贴一把、自动生成或自己设置密码、是否允许用密码 SSH 登录。
- 建好后弹出地址、用户和密码，只显示这一次。

**稳定性**
- 修复：面板查询虚拟机时偶尔把整个 Incus 卡死（所有 incus 命令都不返回，只能重启服务）。
- 启用画面时先正常关机（60 秒没关再强制），设置好再开回来；中途出错也会开回来。

---

- **VM screen, in its own window like a VMware / PVE console:** firmware, boot, login prompt and network errors all visible; reconnects by itself across restarts.
- Watch-only until you click the screen; a click outside gives keyboard and mouse back.
- **Toolbar:** Ctrl+Alt+Del, screenshot, picture-in-picture (floats above other windows), full screen.
- **Side panel:**
  - state, address and power;
  - type root / the password (never shown);
  - common keys and Ctrl+Alt+F1–F6;
  - the command library;
  - typing any text key by key.
- PVE guests open in the same window.
- Fix: a VM switched to its own LAN address stayed on "waiting for the router" and its shell would not open: SELinux in the VM blocked incus-agent. New VMs guard against it; existing ones get a one-click fix.
- Addresses are labelled NAT or LAN.
- Choose root's keys and password when creating a VM; the login is shown once afterwards.
- Fix: the panel's polling could freeze the whole Incus API.

## 1.2.1 · 2026-11-22

**代理**
- 新增「在线与访问」：在线用户从哪些地址、哪个国家、经哪个节点连进来；访问记录（谁访问了哪个网站和端口、几次、是否被规则拦截），可按用户和关键词筛选或只看被拦截的；最近 24 小时访问最多的网站。访问记录保留 30 天。
- Xray 版本可以选择和切换（GitHub 正式版 / 测试版，或总是用最新版）；切换先预览，可撤销。
- 新建或修改节点时检查端口是否被占用、本机防火墙是否放行；保存后可顺手放行防火墙，并在已配对的 Wharf 路由器上映射端口，每一步先预览、确认后才执行。节点列表也可一键「在路由器上映射」。
- 流量统计与在线状态改为每 20 秒更新。

---

- Proxy: new Online & access tab — who is connected from where and through which node, what sites they visited (with rule blocks), top destinations in 24 h; kept 30 days.
- Pick and switch the Xray version (stable / pre-release / always latest), with preview and undo.
- Node ports are checked for conflicts and firewall; after saving, open the firewall and map the port on a paired Wharf router, each step previewed first.
- Traffic and online status refresh every 20 seconds.

## 1.2.0 · 2026-11-22

**网站**
- 网站详情改为整页设置，左侧分类：概览、域名与跳转、目标、HTTPS、访问控制与防护、访客统计、访问日志、诊断、关联（PHP 网站另有 PHP）。顶部一键打开网站、项目、容器或网站文件夹。
- 域名可以随时增删，指定主域名；其他域名可「同样访问」或「301 / 302 跳转到主域名」（保留路径）。一键加上 www / 不带 www 并跳转。改主域名时网站文件夹一起改名。
- 网站列表按主域名自动归类，也可以自定义分组；每行显示目标（可直接跳过去）、隧道 / 直连、证书、真人访客和打开按钮。
- 建站或改域名时检查每个域名的 DNS：已指向本机 / 隧道 / 别处 / 没有解析；在 DNS 账号里的域名可一键创建或修改解析，先预览、确认后才改。

**访客统计**
- 修复：经 Cloudflare 隧道或橙云代理的访客被记成内网地址。现在统计、日志和 IP 黑白名单都按真实访客 IP。
- 统计区分真人访客、新访客 / 回访，以及搜索引擎、AI 爬虫、社交预览、监控、脚本、扫描器。

**Cloudflare**
- Cloudflare 页面首次进入是连接向导：能做什么、令牌需要哪些权限（逐项说明用途）、粘贴并检查。令牌在 Cloudflare 页面添加和更换。

**文件管理**
- 常见文件夹旁标注用途（系统配置、系统日志、网站文件、应用、Docker 数据……），系统目录标「勿动」，进入时说明里面是什么。

---

- Site details are now a full page with sections on the left; shortcuts to open the site, its project, container or folder.
- Edit a site's names any time: pick the primary; others serve the site too or redirect to it (301 / 302, path kept). Changing the primary renames the site folder.
- The site list groups sites by registered domain or a group you name, and shows target, tunnel / direct, certificate and real visitors.
- DNS is checked for every name when adding or editing a site; records in a DNS account can be created or fixed in one click, after a preview.
- Fix: visitors through a Cloudflare Tunnel or proxy were logged with an internal address. Stats, logs and IP rules now use the real visitor.
- Visitor stats separate people, new and returning visitors, and search, AI, social, monitoring, script and scanner traffic.
- The Cloudflare page starts with a connect wizard explaining each token permission; tokens are added and replaced there.
- Files labels common folders in plain words and marks system ones to leave alone.

## 1.1.1 · 2026-11-17

- 修复：内存很小、没有 swap 的机器安装桌面时 dnf 被系统杀掉。安装桌面、软件包、原生数据库、原生 PHP、虚拟机组件时临时加 swap，装完删除；仍不够时说明原因。

---

- Fix: on small machines without swap, dnf was killed while installing the desktop. Installs now add temporary swap and explain when memory still runs out.

## 1.1.0 · 2026-11-17

- 公网访问：安装时检测公网 IP 并询问是否对公网开放；向导和设置里可选公网 / Tailscale / Cloudflare 隧道 / 只在局域网；`sudo berth admin public on|off`。
- 面板内网 / 外网地址；添加主机命令按地址给出。
- 邀请朋友（权限预设、配额）；远程桌面和虚拟机桌面的免注册分享链接。
- Xray 代理扩展；Wharf 端口检查。
- 安装前显示建议配置与本机配置；内存紧张时不再一直等待。
- 文案全面修正；修复设了安全入口时文件分享打不开。

---

- Public access chosen at install (internet / Tailscale / Cloudflare Tunnel / LAN); `sudo berth admin public on|off`.
- Panel internal / external addresses; invitations with permission presets; share links for remote and VM desktops.
- Xray proxy extension; Wharf port check; specs shown before installs; texts fixed throughout.

## 1.0.0 · 2026-11-16

- 第一个公开版本。/ First public release.
