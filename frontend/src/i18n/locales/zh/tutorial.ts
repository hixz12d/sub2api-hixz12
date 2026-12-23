export default {
  tutorial: {
    title: '新手教程',
    description: '用 CC Switch 或 Magpie 接入 Claude Code、Codex 和 Gemini CLI',
    intro: '用 CC Switch 或 Magpie 接入，四步完成。先选接入方式，下面的内容会跟着变。',
    chooseApp: '选择接入方式',
    recommended: '{name}（推荐）',
    magpie: {
      installTitle: '安装 Magpie',
      installText: '到官网下载与你系统对应的版本（Windows / macOS / Linux）并安装。',
      download: '前往 Magpie 下载',
      keyText: '任意分组的密钥都可以，Magpie 只会显示这个分组能用的模型。',
      noKey: '还没有可用的密钥。',
      importText: '点按钮后会打开 Magpie 的导入页面，在 Magpie 弹窗里点 Add（已经导入过则是 Replace）。',
      imageAlt: '导入到 Magpie 并选择模型的过程',
      useTitle: '选模型并使用',
      useText: '在 Magpie 的 Agents 页给你的工具选本站的模型，也可以用下面的终端命令（把模型名换成实际的）。然后重新打开终端使用。',
      modelPlaceholder: '模型名'
    },
    chooseLine: '选择线路',
    chooseTool: '选择工具',
    mainLine: '主站（推荐）',
    mainLineHint: '已开代理选这个',
    install: {
      title: '安装 CC Switch',
      text: '到官方 GitHub 下载与你系统对应的安装包（Windows / macOS / Linux），装好后打开一次。',
      download: '前往 GitHub 下载'
    },
    key: {
      title: '创建 API 密钥',
      text: '分组要选支持 {tool} 的，选错分组会导入到别的工具里。',
      create: '去创建密钥',
      imageAlt: '创建密钥并选择分组'
    },
    import: {
      title: '一键导入',
      useKey: '使用密钥',
      noKey: '还没有可用于 {tool} 的密钥。',
      loadFailed: '密钥加载失败',
      retry: '重试',
      transport: '连接方式',
      websocket: 'WebSocket（推荐）',
      http: 'HTTP',
      text: '浏览器询问是否打开 CC Switch 时点“打开”，再在弹窗里确认导入。',
      imageAlt: '点击导入、确认、启用的过程'
    },
    manual: {
      show: '导入没反应？展开手动配置',
      hide: '收起手动配置',
      text: '在 CC Switch 里选中 {tool}，点“添加供应商”，选自定义配置，填下面几项。请求地址照抄即可，不要自己加 /v1。',
      name: '名称',
      endpoint: '请求地址',
      model: '模型',
      copy: '复制'
    },
    test: {
      title: '启用并测试',
      text: '在 CC Switch 里启用刚导入的供应商，关掉终端重新打开，运行 {command}，发一句“你好”。收到回复就成功了。',
      imageAlt: '测试成功'
    },
    faq: {
      title: '常见问题',
      slow: { q: '访问速度太慢？', a: '换一条线路（页面上方“选择线路”），然后重新导入一次。开了代理用主站，没开代理用另一条。' },
      import: { q: '点“导入”没有反应', a: '确认 CC Switch 已安装并打开过一次；仍不行就按第 3 步的手动配置。' },
      magpieImport: { q: '点“导入 Magpie”没有打开软件', a: '确认 Magpie 已安装并打开过一次，再点一次按钮。没安装时导入页面会提示下载。' },
      magpieNotWorking: { q: '配好了还是用不了', a: '确认 Agents 页里选的是本站的模型，并重新打开终端。' },
      notWorking: { q: '配好了还是用不了', a: '确认供应商已启用，并重新打开终端。' },
      unauthorized: { q: '提示 401', a: '密钥没复制完整，或密钥已停用。' },
      balance: { q: '提示余额不足或没有可用模型', a: '检查余额，以及密钥所在的分组。' }
    }
  }
}
