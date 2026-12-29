import meta from "./meta.json";
import { useEffect, useState } from "react";

// Everything this page says, in the three languages the gcc³ apps speak.
// Kept inside the page folder so Pob stays a self-contained thing.
const STRINGS = {
  en: {
    // The English title is the one a search result carries, so it is kept
    // where the rest of the page's search metadata lives.
    title: meta.seo.title,
    eyebrow: "Perception & Operation Bridge",
    tagline: "Gives AI a pair of eyes and a pair of hands on your desktop.",
    lede: "Pob is an overlay. It sits on top of whatever application you point it at, perceives that application through the window that contains it, and operates it — pointer, keys, and everything in between. Applications with no API get one.",
    shotAlt: "An empty Pob overlay window on macOS, its toolbar along the top: settings, log, capture, record, play, target, crop, screenshot, hand, lock and undo",
    download: "Download Pob",
    downloadFor: "Download for {platform}",
    source: "Source on GitHub",
    docs: "Documentation",
    platformNames: { windows: "Windows", macos: "macOS", linux: "Linux" },
    archLabel: "Processor architecture",
    capabilitiesTitle: "What it can do",
    capabilities: [
      { term: "Sees", detail: "Screen capture of the window underneath, on demand or as the macro runs." },
      { term: "Points", detail: "Absolute mouse movement, clicks, drags and scrolls." },
      { term: "Types", detail: "Text entry and named key presses, including modifiers and function keys." },
      { term: "Remembers", detail: "Every session is written to its own folder, so you can read back what happened." },
      { term: "Repeats", detail: "Record a run once and replay it as a macro, as often as you like." },
      { term: "Watches", detail: "A once block sits on the screen and plays again every time what it sees changes into something its condition holds of." },
      { term: "Reaches out", detail: "run(\"…\") hands a line to the shell, and launch(\"Firefox\") opens an application and fits its window into the frame — so a macro recorded on your desktop lands correctly on a machine nobody has arranged first." },
      { term: "Travels", detail: "Windows, macOS and Linux — including a Windows VM driven from a Mac, and Linux microVMs it launches itself." },
    ],
    macroTitle: "Macro PSL — step through one",
    macroLedeBefore: "A macro is read line by line. Where a line needs a judgement rather than a number, it holds an instruction in ",
    macroLedeMiddle: " delimiters, and that instruction is answered from what is on screen before the line runs. So a step can say ",
    macroLedeEmphasis: "the message box",
    macroLedeAfter: " instead of guessing at a coordinate that moves the next time the window resizes.",
    footnoteBefore: "The instruction language is ",
    footnoteAfter: ", written by the same hand and usable on its own.",
    macro: {
      step: "step",
      restart: "start over",
      perceive: "perceive",
      operate: "operate",
      watch: "watch",
      idle: "pob",
      statuses: [
        "Ready.",
        "Pointer to 398, 915",
        "Click",
        "Looking at the screen — is a chat window open?",
        "Looking for another unread message, up to 10 times",
        "Reading the layout for the message box — x = 512",
        "Click",
        "Writing a reply to what is on screen",
        "Return",
        "No unread messages left",
        "",
        "Watching. A second later the screen looks different — is that a new message?",
        "Reading the layout again — the list has scrolled, x = 486",
        "Click",
        "Writing a reply to the message that just arrived",
        "Return",
        "Still watching. The next change asks again.",
      ],
      answers: {
        3: "yes",
        4: "1 unread",
        5: "512",
        7: "\"On my way — see you at 7.\"",
        11: "yes",
        12: "486",
        14: "\"Got it — thanks!\"",
      },
      comment: "// Reply to every unread message, then keep replying as they arrive.",
      slots: [
        "a chat window is open",
        "another unread message in the list",
        "the x offset to the message box",
        "a short reply to the message on screen",
        "a new message has arrived",
        "the x offset to the message box",
        "a short reply to it",
      ],
    },
    waysTitle: "Five ways to drive it",
    ways: [
      {
        name: "From an AI client",
        body: "Pob speaks MCP, so Claude Code, Claude Desktop and Gemini CLI can see the screen and work the machine themselves. Ask for the thing you want done and let the client do it.",
      },
      {
        name: "From a macro",
        body: "Record what you do once, then replay it. A recorded macro is an editable text file, so you can go back in and replace a brittle coordinate with an instruction.",
      },
      {
        name: "From your phone",
        body: "Every running instance serves a remote control page. Open it on a phone on the same network to watch what Pob sees and drive it from the couch.",
      },
      {
        name: "From the keyboard client",
        body: "A desktop keyboard and trackpad that types into the machine Pob is running on — useful when the machine you are driving is a VM or across the room.",
      },
      {
        name: "In a machine of its own",
        body: "pob launch --msb starts Pob on a Linux microVM — its own kernel, its own screen, Firefox in it, and a copy of your ~/.pob — so a macro can run while you keep using this one. Every launch is a fresh machine, and --count 10 is ten of them side by side.",
      },
    ],
    commandsTitle: "The pob command",
    commandsLede: "Every install puts a pob on your PATH — the same instance the overlay is working in, driven from a terminal.",
    commands: {
      details: [
        "Start the app on that instance. Named none and it asks which; pob on its own prints the machine — the instances and their state, and any microVMs with their addresses. --fullscreen puts the overlay over the whole display, with nothing of Pob's on it.",
        "Execute src/main.macro.psl on the running instance — the toolbar's Execute button, from a terminal. pob stop stops it.",
        "Reads the macro and this machine and prints what is wrong with either — psl, the key behind it, the app, the settings file. It asks nothing of a running Pob, so it answers before there is one.",
        "Register the MCP server with the agent CLIs here — claude, gemini. The server itself starts with the instance.",
      ],
    },
    commandsNoteBefore: "Every command and every flag: ",
    commandsNoteLink: "the CLI reference",
    commandsNoteAfter: ".",
    startTitle: "Getting started",
    install: {
      body: "One command on macOS and Linux. It works out which release fits this machine, downloads it, and puts it where a hand would have — Pob.app in Applications on a Mac, the app tree and a link on Linux. Either way the pob command lands on your PATH, and there is no toolchain to install first.",
      platformsLabel: "Platform",
      platforms: { unix: "macOS · Linux", windows: "Windows" },
      notes: {
        unix: [
          "On Linux it installs for you alone, under ~/.local; pipe it into sudo sh instead and it installs for everyone. On macOS an admin account needs no sudo to write to /Applications. Anything after sh -s -- reaches the install: --prefix DIR, --bin DIR, --version VER, or --uninstall to take it back off again.",
          "macOS then needs two permissions. Screen Recording asks for itself the first time Pob captures anything; Accessibility never asks — open the pane and add Pob by hand, or every click is dropped in silence. Pob checks both at launch and says which is missing, with a button that opens the right pane — and after an update, when the switches read as on while nothing works, its Reset Permissions and Quit clears them to be granted afresh.",
        ],
        windows: [
          "Windows has no one-liner yet. Take the zip for your machine, unzip it, and run the line above from inside the folder — the app goes somewhere permanent and the pob command lands on your PATH.",
        ],
      },
      copy: "copy",
      copied: "copied",
      zip: "Get the zip →",
      updateBody: "Keeps itself current from there: this installs the latest release over the copy that ran it and leaves ~/.pob — settings, instances, macros and logs — untouched. Quit Pob first: the app being replaced is the app running. pob update --check asks whether there is a newer one and changes nothing.",
    },
    steps: [
      {
        lead: "Install it",
        body: " — the command above, or the release zip for your platform, unpacked and installed by hand.",
      },
      {
        lead: "Open it over the app",
        body: " you want automated. Pob floats above it and reads that window.",
      },
      {
        lead: "Give it an instruction",
        body: ", record a macro, or connect an AI client to its MCP server and let the client take it from there.",
      },
    ],
    releases: "Releases",
  },

  zh: {
    title: "Pob — Perception & Operation Bridge",
    eyebrow: "Perception & Operation Bridge",
    tagline: "给 AI 一双眼睛和一双手，放在你的桌面上。",
    lede: "Pob 是一层浮窗。它浮在你指给它的那个应用之上，透过承载这个应用的窗口去感知它，然后操作它 —— 指针、按键，以及两者之间的一切。没有 API 的应用，从此有了一个。",
    shotAlt: "macOS 上一个空的 Pob 浮窗，顶部是工具栏：设置、日志、捕获、录制、播放、定位、裁剪、截图、手动、锁定和撤销",
    download: "下载 Pob",
    downloadFor: "下载 {platform} 版",
    source: "在 GitHub 查看源码",
    docs: "文档",
    platformNames: { windows: "Windows", macos: "macOS", linux: "Linux" },
    archLabel: "处理器架构",
    capabilitiesTitle: "它能做什么",
    capabilities: [
      { term: "看", detail: "对下方窗口截屏 —— 按需截，或者在宏运行的过程中截。" },
      { term: "指", detail: "绝对坐标的鼠标移动、点击、拖拽和滚动。" },
      { term: "打字", detail: "文本输入和按名字指定的按键，包括修饰键和功能键。" },
      { term: "记得", detail: "每次会话都写进自己的文件夹，事后可以回头读发生了什么。" },
      { term: "重复", detail: "把一次操作录下来，之后想重放多少次就多少次。" },
      { term: "守着", detail: "一个 once 块守在屏幕上，每当画面变成满足条件的样子，就把块里的内容再跑一遍。" },
      { term: "伸出手去", detail: "run(\"…\") 把一行命令交给 shell，launch(\"Firefox\") 打开一个应用并把它的窗口摆进框里 —— 所以在你桌面上录的宏，落到一台没人事先布置过的机器上也能对得上。" },
      { term: "跨平台", detail: "Windows、macOS 和 Linux —— 包括从 Mac 驱动一台 Windows 虚拟机，以及它自己启动的 Linux microVM。" },
    ],
    macroTitle: "Macro PSL —— 逐行走一遍",
    macroLedeBefore: "宏是一行一行读的。当某一行需要的是判断而不是数字时，它就用 ",
    macroLedeMiddle: " 包住一句指令；在这一行真正执行之前，这句指令会根据屏幕上的内容得到回答。于是一步可以直接说",
    macroLedeEmphasis: "「消息框」",
    macroLedeAfter: "，而不用去猜一个下次窗口一改大小就失效的坐标。",
    footnoteBefore: "这门指令语言是 ",
    footnoteAfter: "，出自同一人之手，也可以单独使用。",
    macro: {
      step: "下一步",
      restart: "重来",
      perceive: "感知",
      operate: "操作",
      watch: "守着",
      idle: "pob",
      statuses: [
        "就绪。",
        "指针移到 398, 915",
        "点击",
        "看一眼屏幕 —— 聊天窗口开着吗？",
        "找下一条未读消息，最多找 10 次",
        "读取消息框的位置 —— x = 512",
        "点击",
        "根据屏幕上的内容写一句回复",
        "回车",
        "没有未读消息了",
        "",
        "守着屏幕。一秒之后画面变了 —— 是来新消息了吗？",
        "重新读一次消息框的位置 —— 列表滚动过了，x = 486",
        "点击",
        "给刚到的这条消息写一句回复",
        "回车",
        "继续守着。下一次画面变化，再问一遍。",
      ],
      answers: {
        3: "是",
        4: "还有 1 条未读",
        5: "512",
        7: "「在路上了 —— 七点见。」",
        11: "是",
        12: "486",
        14: "「收到 —— 谢啦！」",
      },
      comment: "// 回复每一条未读消息，然后一直守着新来的。",
      slots: [
        "聊天窗口开着",
        "列表里还有一条未读消息",
        "消息框的横向偏移",
        "针对屏幕上这条消息的一句简短回复",
        "来了一条新消息",
        "消息框的横向偏移",
        "针对这条消息的一句简短回复",
      ],
    },
    waysTitle: "五种驱动方式",
    ways: [
      {
        name: "从 AI 客户端",
        body: "Pob 说 MCP，所以 Claude Code、Claude Desktop 和 Gemini CLI 可以自己看屏幕、自己动手。你说你要什么，剩下的交给客户端。",
      },
      {
        name: "从一个宏",
        body: "把要做的事录一遍，之后重放。录下来的宏是一个可编辑的文本文件，你可以回去把一个脆弱的坐标换成一句指令。",
      },
      {
        name: "从手机",
        body: "每个运行中的实例都提供一个远程控制页面。在同一网络下的手机上打开它，就能看到 Pob 看到的画面，并且在沙发上操作它。",
      },
      {
        name: "从键盘客户端",
        body: "一个桌面键盘和触控板，直接输入到 Pob 所在的那台机器 —— 当你操作的是虚拟机、或者那台机器在房间另一头时很有用。",
      },
      {
        name: "在一台它自己的机器里",
        body: "pob launch --msb 把 Pob 开在一台 Linux microVM 里 —— 自己的内核、自己的屏幕、里面装着 Firefox，还有一份你的 ~/.pob —— 宏在那边跑，这台机器你接着用。每次启动都是一台全新的机器，--count 10 就是十台并排。",
      },
    ],
    commandsTitle: "pob 命令",
    commandsLede: "每一次安装都会把 pob 放进你的 PATH —— 浮窗正在操作的那个实例，从终端来驱动。",
    commands: {
      details: [
        "启动指定的实例。不指名它会问你启动哪一个；单独一个 pob 则把整台机器打出来 —— 各实例和它们的状态，还有 microVM 和各自的地址。--fullscreen 把浮窗铺满整个屏幕，Pob 自己的东西一件不留。",
        "在运行中的实例上执行 src/main.macro.psl —— 工具栏上的 Execute 按钮，从终端按下。pob stop 停下它。",
        "读一遍宏，也读一遍这台机器，把两边不对的地方都打出来 —— psl、它背后的密钥、应用、设置文件。它不需要 Pob 在跑，所以在一切开始之前就能给出答案。",
        "把 MCP 服务注册到这台机器上的 agent CLI —— claude、gemini。服务本身随实例一起启动。",
      ],
    },
    commandsNoteBefore: "每个命令、每个参数：",
    commandsNoteLink: "CLI 文档",
    commandsNoteAfter: "。",
    startTitle: "开始使用",
    install: {
      body: "macOS 和 Linux 上一条命令就够。它会判断这台机器该用哪个 release，下载下来，然后放到手动安装本来会放的地方 —— Mac 上是「应用程序」里的 Pob.app，Linux 上是应用目录加一个链接。两种情况下 pob 命令都会进入你的 PATH，事先也不需要装任何工具链。",
      platformsLabel: "平台",
      platforms: { unix: "macOS · Linux", windows: "Windows" },
      notes: {
        unix: [
          "Linux 上默认只为你一个人装，装在 ~/.local 下；改成管道给 sudo sh，就是为所有人装。macOS 上管理员账户写 /Applications 不需要 sudo。sh -s -- 后面的东西都会传给安装过程：--prefix DIR、--bin DIR、--version VER，或者用 --uninstall 把它卸掉。",
          "macOS 之后还要两项权限。「屏幕录制」会在 Pob 第一次截屏时自己弹出来问；「辅助功能」从不主动问 —— 打开那一栏，手动把 Pob 加进去，否则点击会被悄无声息地丢掉。Pob 每次启动都会检查这两项，缺哪项就说哪项，还带一个直达对应设置页的按钮 —— 更新之后开关看着是开的、实际却不生效时，它的「重置权限并退出」能把权限清掉重新授一遍。",
        ],
        windows: [
          "Windows 暂时还没有一行命令。下载适合你机器的 zip，解压，然后在文件夹里运行上面这行 —— 应用会装到一个固定的位置，pob 命令也会进入你的 PATH。",
        ],
      },
      copy: "复制",
      copied: "已复制",
      zip: "下载 zip →",
      updateBody: "之后它自己保持更新：这条命令把最新的 release 装到运行它的那份之上，而 ~/.pob —— 设置、实例、宏和日志 —— 不会被碰。先退出 Pob：被替换的正是在跑的那个应用。pob update --check 只问有没有更新的版本，什么都不改。",
    },
    steps: [
      {
        lead: "装上它",
        body: " —— 上面那条命令，或者下载你平台的 release zip，解压后手动装。",
      },
      {
        lead: "把它开在目标应用之上",
        body: "。Pob 会浮在上面，读取那个窗口。",
      },
      {
        lead: "给它一句指令",
        body: "、录一个宏，或者把 AI 客户端接到它的 MCP 服务上，剩下的交给客户端。",
      },
    ],
    releases: "Releases",
  },

  ja: {
    title: "Pob — Perception & Operation Bridge",
    eyebrow: "Perception & Operation Bridge",
    tagline: "AI に、デスクトップを見る目と動かす手を。",
    lede: "Pob はオーバーレイです。指定したアプリの上に浮かび、そのアプリを収めているウィンドウを通して知覚し、そして操作します。ポインタ、キー、その間のすべて。API を持たないアプリにも、これで一つ。",
    shotAlt: "macOS 上の空の Pob オーバーレイウィンドウ。上端にツールバー：設定、ログ、キャプチャ、録画、再生、ターゲット、切り抜き、スクリーンショット、手のひら、ロック、元に戻す",
    download: "Pob をダウンロード",
    downloadFor: "{platform} 版をダウンロード",
    source: "GitHub のソース",
    docs: "ドキュメント",
    platformNames: { windows: "Windows", macos: "macOS", linux: "Linux" },
    archLabel: "プロセッサアーキテクチャ",
    capabilitiesTitle: "できること",
    capabilities: [
      { term: "見る", detail: "下にあるウィンドウのスクリーンキャプチャ。必要なときにも、マクロの実行中にも。" },
      { term: "指す", detail: "絶対座標でのマウス移動、クリック、ドラッグ、スクロール。" },
      { term: "打つ", detail: "テキスト入力と、名前で指定するキー。修飾キーとファンクションキーを含みます。" },
      { term: "残す", detail: "セッションごとに専用のフォルダへ記録。あとから何が起きたかを読み返せます。" },
      { term: "繰り返す", detail: "一度録っておけば、マクロとして何度でも再生できます。" },
      { term: "見張る", detail: "once ブロックは画面に張りついて、見えているものが条件に合う姿へ変わるたび、中身をもう一度走らせます。" },
      { term: "外へ手を伸ばす", detail: "run(\"…\") は一行をシェルへ渡し、launch(\"Firefox\") はアプリを開いてそのウィンドウを枠へ収めます —— だからあなたの机で録ったマクロが、誰も整えていない機械の上でも正しく着地します。" },
      { term: "渡り歩く", detail: "Windows・macOS・Linux。Mac から動かす Windows VM も、自分で立ち上げる Linux の microVM も含めて。" },
    ],
    macroTitle: "Macro PSL —— 一行ずつ辿る",
    macroLedeBefore: "マクロは一行ずつ読まれます。数値ではなく判断が要る行では、指示を ",
    macroLedeMiddle: " で囲んで持たせます。その指示は、行が実行される前に画面の内容から答えが決まります。だから一手を",
    macroLedeEmphasis: "「メッセージ欄」",
    macroLedeAfter: "と書けます。ウィンドウの大きさが変わった途端にずれる座標を当てにいく必要はありません。",
    footnoteBefore: "この指示の言語は ",
    footnoteAfter: "。同じ手で書かれ、単体でも使えます。",
    macro: {
      step: "次の行",
      restart: "最初から",
      perceive: "知覚",
      operate: "操作",
      watch: "見張り",
      idle: "pob",
      statuses: [
        "準備完了。",
        "ポインタを 398, 915 へ",
        "クリック",
        "画面を見る —— チャットウィンドウは開いている？",
        "次の未読メッセージを探す（最大 10 回）",
        "メッセージ欄の位置を読む —— x = 512",
        "クリック",
        "画面の内容に対する返信を書く",
        "Return",
        "未読はもうありません",
        "",
        "画面を見張る。一秒後、表示が変わった —— 新しいメッセージ？",
        "メッセージ欄の位置を読み直す —— リストがスクロールした、x = 486",
        "クリック",
        "今届いたメッセージへの返信を書く",
        "Return",
        "見張りは続きます。次に画面が変われば、また訊きます。",
      ],
      answers: {
        3: "はい",
        4: "未読 1 件",
        5: "512",
        7: "「今向かっています —— 7 時に。」",
        11: "はい",
        12: "486",
        14: "「了解 —— ありがとう！」",
      },
      comment: "// 未読メッセージすべてに返信して、そのあとは新着を待ち続ける。",
      slots: [
        "チャットウィンドウが開いている",
        "リストに未読メッセージがもう一件ある",
        "メッセージ欄までの横方向のオフセット",
        "画面のメッセージへの短い返信",
        "新しいメッセージが届いた",
        "メッセージ欄までの横方向のオフセット",
        "そのメッセージへの短い返信",
      ],
    },
    waysTitle: "動かし方は五つ",
    ways: [
      {
        name: "AI クライアントから",
        body: "Pob は MCP を話します。Claude Code、Claude Desktop、Gemini CLI がそのまま画面を見て、機械を操作できます。やってほしいことを伝えれば、あとはクライアントの仕事です。",
      },
      {
        name: "マクロから",
        body: "一度やって見せて、あとは再生。録ったマクロは編集できるテキストファイルなので、壊れやすい座標をあとから指示に置き換えられます。",
      },
      {
        name: "スマートフォンから",
        body: "動いているインスタンスはどれもリモート操作ページを提供します。同じネットワークのスマートフォンで開けば、Pob が見ているものを見ながらソファから操作できます。",
      },
      {
        name: "キーボードクライアントから",
        body: "Pob が動いている機械へ打ち込むデスクトップキーボードとトラックパッド。相手が VM のときや、部屋の向こうにあるときに効きます。",
      },
      {
        name: "専用の機械の中で",
        body: "pob launch --msb は、Pob を Linux の microVM の上で立ち上げます —— 専用のカーネル、専用の画面、中には Firefox、そしてあなたの ~/.pob の写し。マクロは向こうで走り、この機械はあなたのままです。起動のたびに新品の機械で、--count 10 なら十台が並びます。",
      },
    ],
    commandsTitle: "pob コマンド",
    commandsLede: "インストールすると pob が PATH に入ります。オーバーレイが操作しているのと同じインスタンスを、ターミナルから動かすためのものです。",
    commands: {
      details: [
        "そのインスタンスでアプリを起動します。指定がなければどれかを訊き、pob だけなら機械そのものを印字します —— 各インスタンスとその状態、microVM とそのアドレスまで。--fullscreen はオーバーレイを画面全体に広げ、Pob 自身のものは何も残しません。",
        "動いているインスタンスで src/main.macro.psl を実行 —— ツールバーの Execute を、ターミナルから。止めるのは pob stop。",
        "マクロとこの機械を読み、どちらの側の不備も印字します —— psl、その裏の鍵、アプリ、設定ファイル。動いている Pob には何も求めないので、始まる前に答えが出ます。",
        "このマシンのエージェント CLI —— claude、gemini —— に MCP サーバーを登録します。サーバー自体はインスタンスとともに起動します。",
      ],
    },
    commandsNoteBefore: "すべてのコマンドとフラグは ",
    commandsNoteLink: "CLI リファレンス",
    commandsNoteAfter: " に。",
    startTitle: "はじめかた",
    install: {
      body: "macOS と Linux は一行で終わります。このマシンに合うリリースを見つけて取ってきて、手で入れたのと同じ場所へ置きます —— Mac なら「アプリケーション」の Pob.app、Linux ならアプリ本体とリンク。どちらでも pob コマンドが PATH に入り、先に用意しておくツールチェーンもありません。",
      platformsLabel: "プラットフォーム",
      platforms: { unix: "macOS · Linux", windows: "Windows" },
      notes: {
        unix: [
          "Linux では既定であなた一人のために ~/.local へ、sudo sh へ渡せば全員のために入ります。macOS の管理者アカウントなら /Applications へ書くのに sudo は要りません。sh -s -- のあとに書いたものはインストールへ渡ります：--prefix DIR、--bin DIR、--version VER、外すときは --uninstall。",
          "macOS はこのあと権限を二つ求めます。画面収録は、Pob が初めて画面を撮るときに自分から訊いてきます。アクセシビリティは決して訊いてきません —— その欄を開いて Pob を手で足してください。それまで、クリックは黙って捨てられます。Pob は起動のたびに両方を確かめ、足りないほうを名指しして、正しい設定画面を開くボタンを添えます —— 更新のあと、スイッチはオンに見えるのに何も効かないときは、その「権限をリセットして終了」で消してから、あらためて。",
        ],
        windows: [
          "Windows にはまだ一行がありません。マシンに合う zip を取って展開し、そのフォルダの中で上の行を実行します —— アプリは定位置に入り、pob コマンドが PATH に入ります。",
        ],
      },
      copy: "コピー",
      copied: "コピーしました",
      zip: "zip を入手 →",
      updateBody: "あとは自分で最新に保ちます。実行したコピーの上へ最新のリリースを入れ、~/.pob —— 設定・インスタンス・マクロ・ログ —— には触りません。先に Pob を終了してください。置き換えられるのは、動いているまさにそのアプリです。pob update --check は新しいものがあるかを訊くだけで、何も変えません。",
    },
    steps: [
      {
        lead: "インストールする",
        body: "。上の一行か、自分のプラットフォームのリリース zip を展開して手で入れるか。",
      },
      {
        lead: "自動化したいアプリの上で開く",
        body: "。Pob はその上に浮かび、そのウィンドウを読みます。",
      },
      {
        lead: "指示を出す",
        body: "、マクロを録る、あるいは AI クライアントを MCP サーバーにつないで任せる。",
      },
    ],
    releases: "Releases",
  },

  fr: {
    title: "Pob — Perception & Operation Bridge",
    eyebrow: "Perception & Operation Bridge",
    tagline: "Donne à l'IA des yeux et des mains sur votre bureau.",
    lede: "Pob est une surcouche. Il se place au-dessus de l'application que vous lui désignez, la perçoit à travers la fenêtre qui la contient, et la pilote — pointeur, touches, et tout ce qu'il y a entre les deux. Les applications sans API en ont enfin une.",
    shotAlt: "Une fenêtre de surcouche Pob vide sur macOS, sa barre d'outils en haut : réglages, journal, capture, enregistrement, lecture, cible, recadrage, capture d'écran, main, verrou et annuler",
    download: "Télécharger Pob",
    downloadFor: "Télécharger pour {platform}",
    source: "Code source sur GitHub",
    docs: "Documentation",
    platformNames: { windows: "Windows", macos: "macOS", linux: "Linux" },
    archLabel: "Architecture du processeur",
    capabilitiesTitle: "Ce qu'il sait faire",
    capabilities: [
      { term: "Voit", detail: "Capture de la fenêtre en dessous, à la demande ou pendant que la macro tourne." },
      { term: "Pointe", detail: "Déplacements absolus de la souris, clics, glisser-déposer et défilement." },
      { term: "Tape", detail: "Saisie de texte et touches nommées, y compris les modificateurs et les touches de fonction." },
      { term: "Se souvient", detail: "Chaque session est écrite dans son propre dossier, pour relire ensuite ce qui s'est passé." },
      { term: "Répète", detail: "Enregistrez un passage une fois et rejouez-le comme macro, autant de fois que vous voulez." },
      { term: "Surveille", detail: "Un bloc once reste posé sur l'écran et se rejoue chaque fois que ce qu'il voit devient quelque chose que sa condition vérifie." },
      { term: "Va plus loin", detail: "run(\"…\") confie une ligne au shell, et launch(\"Firefox\") ouvre une application et cale sa fenêtre dans le cadre — ainsi une macro enregistrée sur votre bureau tombe juste sur une machine que personne n'a préparée." },
      { term: "Voyage", detail: "Windows, macOS et Linux — y compris une VM Windows pilotée depuis un Mac, et des microVM Linux qu'il lance lui-même." },
    ],
    macroTitle: "Macro PSL — pas à pas",
    macroLedeBefore: "Une macro se lit ligne par ligne. Quand une ligne demande un jugement plutôt qu'un nombre, elle contient une instruction entre délimiteurs ",
    macroLedeMiddle: ", et cette instruction reçoit sa réponse d'après ce qui est à l'écran avant que la ligne ne s'exécute. Une étape peut donc dire ",
    macroLedeEmphasis: "la zone de message",
    macroLedeAfter: " au lieu de deviner une coordonnée qui bougera au prochain redimensionnement de la fenêtre.",
    footnoteBefore: "Le langage d'instructions est ",
    footnoteAfter: ", écrit par la même main et utilisable seul.",
    macro: {
      step: "étape",
      restart: "recommencer",
      perceive: "percevoir",
      operate: "agir",
      watch: "surveiller",
      idle: "pob",
      statuses: [
        "Prêt.",
        "Pointeur sur 398, 915",
        "Clic",
        "Coup d'œil à l'écran — une fenêtre de discussion est-elle ouverte ?",
        "Recherche d'un autre message non lu, jusqu'à 10 fois",
        "Lecture de la disposition pour la zone de message — x = 512",
        "Clic",
        "Rédaction d'une réponse à ce qui est à l'écran",
        "Entrée",
        "Plus aucun message non lu",
        "",
        "Surveillance. Une seconde plus tard, l'écran a changé — est-ce un nouveau message ?",
        "Nouvelle lecture de la disposition — la liste a défilé, x = 486",
        "Clic",
        "Rédaction d'une réponse au message qui vient d'arriver",
        "Entrée",
        "Toujours en surveillance. Le prochain changement reposera la question.",
      ],
      answers: {
        3: "oui",
        4: "1 non lu",
        5: "512",
        7: "« J'arrive — on se voit à 19 h. »",
        11: "oui",
        12: "486",
        14: "« Bien reçu — merci ! »",
      },
      comment: "// Répondre à chaque message non lu, puis continuer à mesure qu'ils arrivent.",
      slots: [
        "une fenêtre de discussion est ouverte",
        "un autre message non lu dans la liste",
        "le décalage x jusqu'à la zone de message",
        "une courte réponse au message à l'écran",
        "un nouveau message est arrivé",
        "le décalage x jusqu'à la zone de message",
        "une courte réponse à ce message",
      ],
    },
    waysTitle: "Cinq façons de le piloter",
    ways: [
      {
        name: "Depuis un client IA",
        body: "Pob parle MCP : Claude Code, Claude Desktop et Gemini CLI peuvent voir l'écran et faire tourner la machine eux-mêmes. Demandez ce que vous voulez voir fait, et laissez le client s'en charger.",
      },
      {
        name: "Depuis une macro",
        body: "Enregistrez une fois ce que vous faites, puis rejouez-le. Une macro enregistrée est un fichier texte modifiable : vous pouvez y revenir et remplacer une coordonnée fragile par une instruction.",
      },
      {
        name: "Depuis votre téléphone",
        body: "Chaque instance en marche sert une page de télécommande. Ouvrez-la sur un téléphone du même réseau pour voir ce que voit Pob et le piloter depuis le canapé.",
      },
      {
        name: "Depuis le client clavier",
        body: "Un clavier et un trackpad de bureau qui tapent sur la machine où tourne Pob — pratique quand la machine pilotée est une VM ou à l'autre bout de la pièce.",
      },
      {
        name: "Dans sa propre machine",
        body: "pob launch --msb démarre Pob dans une microVM Linux — son propre noyau, son propre écran, Firefox dedans, et une copie de votre ~/.pob — pour qu'une macro tourne pendant que vous continuez à utiliser celle-ci. Chaque lancement est une machine neuve, et --count 10 en aligne dix côte à côte.",
      },
    ],
    commandsTitle: "La commande pob",
    commandsLede: "Chaque installation place un pob dans votre PATH — la même instance que celle où travaille la surcouche, pilotée depuis un terminal.",
    commands: {
      details: [
        "Démarre l'app sur cette instance. Sans nom, elle demande laquelle ; pob seul affiche la machine — les instances et leur état, et les éventuelles microVM avec leurs adresses. --fullscreen étend la surcouche sur tout l'écran, sans rien de Pob dessus.",
        "Exécute src/main.macro.psl sur l'instance en marche — le bouton Execute de la barre d'outils, depuis un terminal. pob stop l'arrête.",
        "Lit la macro et cette machine et affiche ce qui ne va pas de chaque côté — psl, la clé derrière, l'app, le fichier de réglages. Elle ne demande rien à un Pob en marche, donc elle répond avant même qu'il y en ait un.",
        "Enregistre le serveur MCP auprès des CLI d'agents présentes ici — claude, gemini. Le serveur lui-même démarre avec l'instance.",
      ],
    },
    commandsNoteBefore: "Toutes les commandes et toutes les options : ",
    commandsNoteLink: "la référence de la CLI",
    commandsNoteAfter: ".",
    startTitle: "Pour commencer",
    install: {
      body: "Une seule commande sur macOS et Linux. Elle détermine quelle version convient à cette machine, la télécharge et la range là où on l'aurait mise à la main — Pob.app dans Applications sur un Mac, l'arborescence de l'app et un lien sous Linux. Dans les deux cas, la commande pob arrive dans votre PATH, sans aucune chaîne d'outils à installer d'abord.",
      platformsLabel: "Plateforme",
      platforms: { unix: "macOS · Linux", windows: "Windows" },
      notes: {
        unix: [
          "Sous Linux, elle installe pour vous seul, dans ~/.local ; redirigez-la plutôt vers sudo sh et elle installe pour tout le monde. Sur macOS, un compte administrateur n'a pas besoin de sudo pour écrire dans /Applications. Tout ce qui suit sh -s -- est transmis à l'installation : --prefix DIR, --bin DIR, --version VER, ou --uninstall pour tout retirer.",
          "macOS demande ensuite deux autorisations. L'enregistrement de l'écran se réclame tout seul la première fois que Pob capture quelque chose ; l'accessibilité ne demande jamais — ouvrez le panneau et ajoutez Pob à la main, sinon chaque clic est ignoré en silence. Pob vérifie les deux au lancement et dit laquelle manque, avec un bouton qui ouvre le bon panneau — et après une mise à jour, quand les interrupteurs semblent activés alors que rien ne marche, son Reset Permissions and Quit les efface pour qu'on les accorde à nouveau.",
        ],
        windows: [
          "Windows n'a pas encore de commande en une ligne. Prenez le zip pour votre machine, décompressez-le et lancez la ligne ci-dessus depuis le dossier — l'app s'installe à un endroit permanent et la commande pob arrive dans votre PATH.",
        ],
      },
      copy: "copier",
      copied: "copié",
      zip: "Obtenir le zip →",
      updateBody: "Ensuite, il se tient à jour tout seul : cette commande installe la dernière version par-dessus la copie qui l'a lancée et laisse ~/.pob — réglages, instances, macros et journaux — intact. Quittez d'abord Pob : l'app remplacée est celle qui tourne. pob update --check demande s'il en existe une plus récente et ne change rien.",
    },
    steps: [
      {
        lead: "Installez-le",
        body: " — la commande ci-dessus, ou le zip de la version pour votre plateforme, décompressé et installé à la main.",
      },
      {
        lead: "Ouvrez-le par-dessus l'app",
        body: " à automatiser. Pob flotte au-dessus et lit cette fenêtre.",
      },
      {
        lead: "Donnez-lui une instruction",
        body: ", enregistrez une macro, ou connectez un client IA à son serveur MCP et laissez-le prendre le relais.",
      },
    ],
    releases: "Releases",
  },

  es: {
    title: "Pob — Perception & Operation Bridge",
    eyebrow: "Perception & Operation Bridge",
    tagline: "Da a la IA un par de ojos y un par de manos en tu escritorio.",
    lede: "Pob es una capa superpuesta. Se coloca encima de la aplicación que le indiques, la percibe a través de la ventana que la contiene y la maneja — puntero, teclas y todo lo que hay entre medias. Las aplicaciones sin API por fin tienen una.",
    shotAlt: "Una ventana superpuesta de Pob vacía en macOS, con su barra de herramientas arriba: ajustes, registro, captura, grabar, reproducir, objetivo, recortar, captura de pantalla, mano, candado y deshacer",
    download: "Descargar Pob",
    downloadFor: "Descargar para {platform}",
    source: "Código fuente en GitHub",
    docs: "Documentación",
    platformNames: { windows: "Windows", macos: "macOS", linux: "Linux" },
    archLabel: "Arquitectura del procesador",
    capabilitiesTitle: "Lo que puede hacer",
    capabilities: [
      { term: "Ve", detail: "Captura de la ventana de debajo, cuando la pidas o mientras corre la macro." },
      { term: "Apunta", detail: "Movimiento absoluto del ratón, clics, arrastres y desplazamiento." },
      { term: "Escribe", detail: "Entrada de texto y pulsaciones de teclas por nombre, incluidas las modificadoras y las de función." },
      { term: "Recuerda", detail: "Cada sesión se guarda en su propia carpeta, para que puedas repasar lo que ocurrió." },
      { term: "Repite", detail: "Graba una ejecución una vez y reprodúcela como macro tantas veces como quieras." },
      { term: "Vigila", detail: "Un bloque once se queda sobre la pantalla y vuelve a ejecutarse cada vez que lo que ve pasa a cumplir su condición." },
      { term: "Llega más lejos", detail: "run(\"…\") le pasa una línea a la shell, y launch(\"Firefox\") abre una aplicación y encaja su ventana en el marco — así una macro grabada en tu escritorio aterriza bien en una máquina que nadie ha preparado antes." },
      { term: "Viaja", detail: "Windows, macOS y Linux — incluida una VM de Windows manejada desde un Mac y microVM de Linux que lanza él mismo." },
    ],
    macroTitle: "Macro PSL — recórrela paso a paso",
    macroLedeBefore: "Una macro se lee línea a línea. Cuando una línea necesita un criterio en lugar de un número, lleva una instrucción entre delimitadores ",
    macroLedeMiddle: ", y esa instrucción se responde a partir de lo que hay en pantalla antes de que la línea se ejecute. Así, un paso puede decir ",
    macroLedeEmphasis: "el cuadro de mensaje",
    macroLedeAfter: " en vez de adivinar una coordenada que se moverá la próxima vez que cambie el tamaño de la ventana.",
    footnoteBefore: "El lenguaje de instrucciones es ",
    footnoteAfter: ", escrito por la misma mano y utilizable por sí solo.",
    macro: {
      step: "paso",
      restart: "empezar de nuevo",
      perceive: "percibir",
      operate: "operar",
      watch: "vigilar",
      idle: "pob",
      statuses: [
        "Listo.",
        "Puntero a 398, 915",
        "Clic",
        "Mirando la pantalla — ¿hay una ventana de chat abierta?",
        "Buscando otro mensaje sin leer, hasta 10 veces",
        "Leyendo la disposición para el cuadro de mensaje — x = 512",
        "Clic",
        "Escribiendo una respuesta a lo que hay en pantalla",
        "Intro",
        "No quedan mensajes sin leer",
        "",
        "Vigilando. Un segundo después la pantalla ha cambiado — ¿es un mensaje nuevo?",
        "Leyendo de nuevo la disposición — la lista se ha desplazado, x = 486",
        "Clic",
        "Escribiendo una respuesta al mensaje que acaba de llegar",
        "Intro",
        "Sigue vigilando. El próximo cambio vuelve a preguntar.",
      ],
      answers: {
        3: "sí",
        4: "1 sin leer",
        5: "512",
        7: "\"Voy de camino — nos vemos a las 7.\"",
        11: "sí",
        12: "486",
        14: "\"Recibido — ¡gracias!\"",
      },
      comment: "// Responde a cada mensaje sin leer y sigue respondiendo a medida que lleguen.",
      slots: [
        "hay una ventana de chat abierta",
        "otro mensaje sin leer en la lista",
        "el desplazamiento x hasta el cuadro de mensaje",
        "una respuesta breve al mensaje en pantalla",
        "ha llegado un mensaje nuevo",
        "el desplazamiento x hasta el cuadro de mensaje",
        "una respuesta breve a ese mensaje",
      ],
    },
    waysTitle: "Cinco formas de manejarlo",
    ways: [
      {
        name: "Desde un cliente de IA",
        body: "Pob habla MCP, así que Claude Code, Claude Desktop y Gemini CLI pueden ver la pantalla y manejar la máquina por sí mismos. Pide lo que quieres que se haga y deja que el cliente se encargue.",
      },
      {
        name: "Desde una macro",
        body: "Graba una vez lo que haces y luego reprodúcelo. Una macro grabada es un archivo de texto editable, así que puedes volver a ella y cambiar una coordenada frágil por una instrucción.",
      },
      {
        name: "Desde tu móvil",
        body: "Cada instancia en marcha sirve una página de control remoto. Ábrela en un móvil de la misma red para ver lo que ve Pob y manejarlo desde el sofá.",
      },
      {
        name: "Desde el cliente de teclado",
        body: "Un teclado y un trackpad de escritorio que escriben en la máquina donde corre Pob — útil cuando la máquina que manejas es una VM o está al otro lado de la habitación.",
      },
      {
        name: "En una máquina propia",
        body: "pob launch --msb arranca Pob en una microVM de Linux — su propio kernel, su propia pantalla, Firefox dentro y una copia de tu ~/.pob — para que una macro se ejecute mientras sigues usando esta. Cada arranque es una máquina nueva, y --count 10 son diez, una al lado de otra.",
      },
    ],
    commandsTitle: "El comando pob",
    commandsLede: "Cada instalación pone un pob en tu PATH — la misma instancia en la que trabaja la capa superpuesta, manejada desde una terminal.",
    commands: {
      details: [
        "Inicia la app en esa instancia. Si no nombras ninguna, pregunta cuál; pob a secas muestra la máquina — las instancias y su estado, y las microVM con sus direcciones. --fullscreen extiende la capa sobre toda la pantalla, sin nada de Pob encima.",
        "Ejecuta src/main.macro.psl en la instancia en marcha — el botón Execute de la barra de herramientas, desde una terminal. pob stop la detiene.",
        "Lee la macro y esta máquina y muestra lo que falla en cualquiera de las dos — psl, la clave que hay detrás, la app, el archivo de ajustes. No le pide nada a un Pob en marcha, así que responde antes de que haya uno.",
        "Registra el servidor MCP en las CLI de agentes de esta máquina — claude, gemini. El servidor en sí arranca con la instancia.",
      ],
    },
    commandsNoteBefore: "Todos los comandos y todas las opciones: ",
    commandsNoteLink: "la referencia de la CLI",
    commandsNoteAfter: ".",
    startTitle: "Primeros pasos",
    install: {
      body: "Un solo comando en macOS y Linux. Averigua qué versión le corresponde a esta máquina, la descarga y la deja donde la habrías puesto a mano — Pob.app en Aplicaciones en un Mac, el árbol de la app y un enlace en Linux. En ambos casos el comando pob llega a tu PATH, y no hay que instalar ninguna cadena de herramientas antes.",
      platformsLabel: "Plataforma",
      platforms: { unix: "macOS · Linux", windows: "Windows" },
      notes: {
        unix: [
          "En Linux se instala solo para ti, en ~/.local; pásalo a sudo sh en su lugar y se instala para todos. En macOS, una cuenta de administrador no necesita sudo para escribir en /Applications. Todo lo que va después de sh -s -- llega a la instalación: --prefix DIR, --bin DIR, --version VER, o --uninstall para quitarlo de nuevo.",
          "Después, macOS necesita dos permisos. Grabación de pantalla lo pide por sí solo la primera vez que Pob captura algo; Accesibilidad nunca lo pide — abre el panel y añade Pob a mano, o cada clic se descartará en silencio. Pob comprueba ambos al arrancar y dice cuál falta, con un botón que abre el panel correcto — y tras una actualización, cuando los interruptores parecen activados pero nada funciona, su Reset Permissions and Quit los borra para concederlos de nuevo.",
        ],
        windows: [
          "Windows aún no tiene un comando de una línea. Descarga el zip para tu máquina, descomprímelo y ejecuta la línea de arriba desde dentro de la carpeta — la app queda en un lugar permanente y el comando pob llega a tu PATH.",
        ],
      },
      copy: "copiar",
      copied: "copiado",
      zip: "Descargar el zip →",
      updateBody: "A partir de ahí se mantiene al día solo: esto instala la última versión sobre la copia que lo ejecutó y deja ~/.pob — ajustes, instancias, macros y registros — intacto. Cierra Pob antes: la app que se reemplaza es la que está en marcha. pob update --check pregunta si hay una más nueva y no cambia nada.",
    },
    steps: [
      {
        lead: "Instálalo",
        body: " — el comando de arriba, o el zip de la versión para tu plataforma, descomprimido e instalado a mano.",
      },
      {
        lead: "Ábrelo sobre la app",
        body: " que quieres automatizar. Pob flota encima y lee esa ventana.",
      },
      {
        lead: "Dale una instrucción",
        body: ", graba una macro o conecta un cliente de IA a su servidor MCP y deja que el cliente siga desde ahí.",
      },
    ],
    releases: "Releases",
  },

  de: {
    title: "Pob — Perception & Operation Bridge",
    eyebrow: "Perception & Operation Bridge",
    tagline: "Gibt der KI ein Paar Augen und ein Paar Hände auf deinem Desktop.",
    lede: "Pob ist ein Overlay. Es legt sich über die Anwendung, auf die du es richtest, nimmt sie durch das Fenster wahr, in dem sie steckt, und bedient sie — Zeiger, Tasten und alles dazwischen. Anwendungen ohne API bekommen eine.",
    shotAlt: "Ein leeres Pob-Overlay-Fenster unter macOS, oben die Werkzeugleiste: Einstellungen, Protokoll, Aufnahme, Aufzeichnen, Abspielen, Ziel, Zuschneiden, Bildschirmfoto, Hand, Sperre und Rückgängig",
    download: "Pob herunterladen",
    downloadFor: "Für {platform} herunterladen",
    source: "Quellcode auf GitHub",
    docs: "Dokumentation",
    platformNames: { windows: "Windows", macos: "macOS", linux: "Linux" },
    archLabel: "Prozessorarchitektur",
    capabilitiesTitle: "Was es kann",
    capabilities: [
      { term: "Sieht", detail: "Bildschirmaufnahme des Fensters darunter, auf Abruf oder während das Makro läuft." },
      { term: "Zeigt", detail: "Absolute Mausbewegungen, Klicks, Ziehen und Scrollen." },
      { term: "Tippt", detail: "Texteingabe und benannte Tastendrücke, einschließlich Modifikator- und Funktionstasten." },
      { term: "Merkt sich", detail: "Jede Sitzung wird in einen eigenen Ordner geschrieben, damit du nachlesen kannst, was passiert ist." },
      { term: "Wiederholt", detail: "Einen Durchlauf einmal aufzeichnen und als Makro abspielen, so oft du willst." },
      { term: "Wacht", detail: "Ein once-Block bleibt auf dem Bildschirm und spielt jedes Mal erneut ab, wenn das, was er sieht, zu etwas wird, auf das seine Bedingung zutrifft." },
      { term: "Greift hinaus", detail: "run(\"…\") reicht eine Zeile an die Shell weiter, und launch(\"Firefox\") öffnet eine Anwendung und passt ihr Fenster in den Rahmen ein — so landet ein auf deinem Desktop aufgezeichnetes Makro auch auf einer Maschine richtig, die vorher niemand eingerichtet hat." },
      { term: "Reist", detail: "Windows, macOS und Linux — einschließlich einer Windows-VM, die von einem Mac aus gesteuert wird, und Linux-microVMs, die es selbst startet." },
    ],
    macroTitle: "Macro PSL — Schritt für Schritt",
    macroLedeBefore: "Ein Makro wird Zeile für Zeile gelesen. Wo eine Zeile ein Urteil statt einer Zahl braucht, enthält sie eine Anweisung zwischen ",
    macroLedeMiddle: "-Begrenzern, und diese Anweisung wird anhand dessen beantwortet, was auf dem Bildschirm steht, bevor die Zeile läuft. So kann ein Schritt ",
    macroLedeEmphasis: "das Nachrichtenfeld",
    macroLedeAfter: " sagen, statt eine Koordinate zu raten, die sich beim nächsten Ändern der Fenstergröße verschiebt.",
    footnoteBefore: "Die Anweisungssprache ist ",
    footnoteAfter: ", aus derselben Hand und auch für sich allein nutzbar.",
    macro: {
      step: "weiter",
      restart: "von vorn",
      perceive: "wahrnehmen",
      operate: "bedienen",
      watch: "wachen",
      idle: "pob",
      statuses: [
        "Bereit.",
        "Zeiger auf 398, 915",
        "Klick",
        "Blick auf den Bildschirm — ist ein Chatfenster offen?",
        "Nach einer weiteren ungelesenen Nachricht suchen, bis zu 10-mal",
        "Layout für das Nachrichtenfeld lesen — x = 512",
        "Klick",
        "Eine Antwort auf das schreiben, was auf dem Bildschirm steht",
        "Eingabe",
        "Keine ungelesenen Nachrichten mehr",
        "",
        "Wacht. Eine Sekunde später sieht der Bildschirm anders aus — ist das eine neue Nachricht?",
        "Layout erneut lesen — die Liste ist gescrollt, x = 486",
        "Klick",
        "Eine Antwort auf die gerade eingetroffene Nachricht schreiben",
        "Eingabe",
        "Wacht weiter. Die nächste Änderung fragt erneut.",
      ],
      answers: {
        3: "ja",
        4: "1 ungelesen",
        5: "512",
        7: "„Bin unterwegs — bis um 7.“",
        11: "ja",
        12: "486",
        14: "„Alles klar — danke!“",
      },
      comment: "// Auf jede ungelesene Nachricht antworten, dann weiter antworten, sobald neue eintreffen.",
      slots: [
        "ein Chatfenster ist offen",
        "eine weitere ungelesene Nachricht in der Liste",
        "der x-Versatz zum Nachrichtenfeld",
        "eine kurze Antwort auf die Nachricht auf dem Bildschirm",
        "eine neue Nachricht ist eingetroffen",
        "der x-Versatz zum Nachrichtenfeld",
        "eine kurze Antwort darauf",
      ],
    },
    waysTitle: "Fünf Wege, es zu steuern",
    ways: [
      {
        name: "Aus einem KI-Client",
        body: "Pob spricht MCP, also können Claude Code, Claude Desktop und Gemini CLI den Bildschirm selbst sehen und die Maschine selbst bedienen. Sag, was erledigt werden soll, und lass den Client machen.",
      },
      {
        name: "Aus einem Makro",
        body: "Zeichne einmal auf, was du tust, und spiel es dann ab. Ein aufgezeichnetes Makro ist eine bearbeitbare Textdatei, du kannst also zurückgehen und eine fragile Koordinate durch eine Anweisung ersetzen.",
      },
      {
        name: "Vom Handy",
        body: "Jede laufende Instanz stellt eine Fernbedienungsseite bereit. Öffne sie auf einem Handy im selben Netzwerk, um zu sehen, was Pob sieht, und es vom Sofa aus zu steuern.",
      },
      {
        name: "Vom Tastatur-Client",
        body: "Eine Desktop-Tastatur mit Trackpad, die in die Maschine tippt, auf der Pob läuft — praktisch, wenn die gesteuerte Maschine eine VM ist oder am anderen Ende des Raums steht.",
      },
      {
        name: "In einer eigenen Maschine",
        body: "pob launch --msb startet Pob in einer Linux-microVM — eigener Kernel, eigener Bildschirm, Firefox darin und eine Kopie deines ~/.pob — damit ein Makro laufen kann, während du diese hier weiter benutzt. Jeder Start ist eine frische Maschine, und --count 10 sind zehn nebeneinander.",
      },
    ],
    commandsTitle: "Der Befehl pob",
    commandsLede: "Jede Installation legt ein pob in deinen PATH — dieselbe Instanz, in der das Overlay arbeitet, gesteuert aus einem Terminal.",
    commands: {
      details: [
        "Startet die App auf dieser Instanz. Ohne Namen fragt es, welche; pob allein gibt die Maschine aus — die Instanzen und ihren Zustand, dazu etwaige microVMs mit ihren Adressen. --fullscreen legt das Overlay über das ganze Display, ohne etwas von Pob darauf.",
        "Führt src/main.macro.psl auf der laufenden Instanz aus — der Execute-Button der Werkzeugleiste, aus einem Terminal. pob stop hält es an.",
        "Liest das Makro und diese Maschine und gibt aus, was an beidem nicht stimmt — psl, der Schlüssel dahinter, die App, die Einstellungsdatei. Es verlangt nichts von einem laufenden Pob, also antwortet es, bevor es eines gibt.",
        "Registriert den MCP-Server bei den Agent-CLIs hier — claude, gemini. Der Server selbst startet mit der Instanz.",
      ],
    },
    commandsNoteBefore: "Jeder Befehl und jede Option: ",
    commandsNoteLink: "die CLI-Referenz",
    commandsNoteAfter: ".",
    startTitle: "Loslegen",
    install: {
      body: "Ein Befehl unter macOS und Linux. Er ermittelt, welches Release zu dieser Maschine passt, lädt es herunter und legt es dorthin, wo man es von Hand hingelegt hätte — Pob.app in Programme auf dem Mac, den App-Baum und einen Link unter Linux. So oder so landet der Befehl pob in deinem PATH, und vorher muss keine Toolchain installiert werden.",
      platformsLabel: "Plattform",
      platforms: { unix: "macOS · Linux", windows: "Windows" },
      notes: {
        unix: [
          "Unter Linux installiert er nur für dich, unter ~/.local; leite ihn stattdessen in sudo sh, und er installiert für alle. Unter macOS braucht ein Administratorkonto kein sudo, um nach /Applications zu schreiben. Alles nach sh -s -- geht an die Installation: --prefix DIR, --bin DIR, --version VER oder --uninstall, um es wieder zu entfernen.",
          "macOS braucht danach zwei Berechtigungen. Bildschirmaufnahme fragt von selbst, wenn Pob zum ersten Mal etwas aufnimmt; Bedienungshilfen fragt nie — öffne den Bereich und füge Pob von Hand hinzu, sonst wird jeder Klick stillschweigend verworfen. Pob prüft beide beim Start und sagt, welche fehlt, mit einem Button, der den richtigen Bereich öffnet — und wenn nach einem Update die Schalter eingeschaltet aussehen, aber nichts funktioniert, löscht sein Reset Permissions and Quit sie, damit sie neu erteilt werden können.",
        ],
        windows: [
          "Für Windows gibt es noch keinen Einzeiler. Lade das Zip für deine Maschine, entpacke es und führe die Zeile oben im Ordner aus — die App kommt an einen festen Ort, und der Befehl pob landet in deinem PATH.",
        ],
      },
      copy: "kopieren",
      copied: "kopiert",
      zip: "Zip holen →",
      updateBody: "Von da an hält es sich selbst aktuell: Das installiert das neueste Release über die Kopie, die es ausgeführt hat, und lässt ~/.pob — Einstellungen, Instanzen, Makros und Protokolle — unangetastet. Beende Pob vorher: Die ersetzte App ist die laufende. pob update --check fragt nur, ob es eine neuere gibt, und ändert nichts.",
    },
    steps: [
      {
        lead: "Installiere es",
        body: " — mit dem Befehl oben oder dem Release-Zip für deine Plattform, entpackt und von Hand installiert.",
      },
      {
        lead: "Öffne es über der App",
        body: ", die du automatisieren willst. Pob schwebt darüber und liest dieses Fenster.",
      },
      {
        lead: "Gib ihm eine Anweisung",
        body: ", zeichne ein Makro auf oder verbinde einen KI-Client mit seinem MCP-Server und lass den Client übernehmen.",
      },
    ],
    releases: "Releases",
  },
};

const LANGUAGES = [
  { code: "en", label: "EN" },
  { code: "zh", label: "ZH" },
  { code: "ja", label: "JP" },
  { code: "fr", label: "FR" },
  { code: "es", label: "ES" },
  { code: "de", label: "DE" },
];

const STORAGE_KEY = "gcc3-lang";

// Remembered choice first, then what the browser asks for, then English.
const initialLanguage = () => {
  try {
    const saved = window.localStorage.getItem(STORAGE_KEY);
    if (saved && STRINGS[saved]) return saved;
  } catch {
    // storage can be unavailable; fall through to the browser's language
  }
  const browser = (navigator.language || "").toLowerCase();
  if (browser.startsWith("zh")) return "zh";
  if (browser.startsWith("ja")) return "ja";
  if (browser.startsWith("fr")) return "fr";
  if (browser.startsWith("es")) return "es";
  if (browser.startsWith("de")) return "de";
  return "en";
};

const useStrings = () => {
  const [language, setLanguage] = useState(initialLanguage);

  useEffect(() => {
    document.documentElement.lang = language;
  }, [language]);

  const choose = (next) => {
    try {
      window.localStorage.setItem(STORAGE_KEY, next);
    } catch {
      // not being able to remember it is not a reason to refuse the change
    }
    setLanguage(next);
  };

  return { t: STRINGS[language], language, languages: LANGUAGES, setLanguage: choose };
};

export { useStrings };
