export default {
  tutorial: {
    title: 'Getting Started',
    description: 'Connect Claude Code, Codex and Gemini CLI with CC Switch or Magpie',
    intro: 'Four steps with CC Switch or Magpie. Pick one first and the page follows.',
    chooseApp: 'Choose an app',
    recommended: '{name} (recommended)',
    magpie: {
      installTitle: 'Install Magpie',
      installText: 'Download the version for your system (Windows / macOS / Linux) from the official site and install it.',
      download: 'Download Magpie',
      keyText: 'A key from any group works. Magpie only lists the models that group can use.',
      noKey: 'You have no usable key yet.',
      importText: 'The button opens the Magpie import page. In the Magpie dialog press Add (or Replace if you imported before).',
      imageAlt: 'Importing into Magpie and choosing a model',
      useTitle: 'Choose a model and go',
      useText: 'On the Agents page in Magpie, pick a model from this site for your tool, or use the command below with a real model name. Then reopen your terminal.',
      modelPlaceholder: 'model-name'
    },
    chooseLine: 'Choose a route',
    chooseTool: 'Choose a tool',
    mainLine: 'Main (recommended)',
    mainLineHint: 'Use this when your proxy is on',
    install: {
      title: 'Install CC Switch',
      text: 'Download the installer for your system (Windows / macOS / Linux) from the official GitHub, then open it once.',
      download: 'Download from GitHub'
    },
    key: {
      title: 'Create an API key',
      text: 'Pick a group that supports {tool}. A key from another group is imported into another tool.',
      create: 'Create a key',
      imageAlt: 'Creating a key and choosing a group'
    },
    import: {
      title: 'One-click import',
      useKey: 'Key',
      noKey: 'You have no key that works with {tool} yet.',
      loadFailed: 'Failed to load keys',
      retry: 'Retry',
      transport: 'Connection',
      websocket: 'WebSocket (recommended)',
      http: 'HTTP',
      text: 'Allow the browser to open CC Switch, then confirm the import in its dialog.',
      imageAlt: 'Import, confirm and enable'
    },
    manual: {
      show: 'Nothing happened? Show manual setup',
      hide: 'Hide manual setup',
      text: 'In CC Switch, select {tool}, add a custom provider and fill in these fields. Copy the request URL as is; do not add /v1.',
      name: 'Name',
      endpoint: 'Request URL',
      model: 'Model',
      copy: 'Copy'
    },
    test: {
      title: 'Enable and test',
      text: 'Enable the imported provider in CC Switch, reopen your terminal, run {command} and say hello. A reply means it works.',
      imageAlt: 'Successful test'
    },
    faq: {
      title: 'FAQ',
      slow: { q: 'Too slow?', a: 'Switch the route at the top of this page and import again. Use Main with a proxy, the other one without.' },
      import: { q: 'The import button does nothing', a: 'Make sure CC Switch is installed and has been opened once, or use the manual setup in step 3.' },
      magpieImport: { q: 'The Magpie button does not open the app', a: 'Make sure Magpie is installed and has been opened once, then press the button again. The import page offers the download if it is missing.' },
      magpieNotWorking: { q: 'Set up but still not working', a: 'Check that the Agents page uses a model from this site and reopen your terminal.' },
      notWorking: { q: 'Set up but still not working', a: 'Check that the provider is enabled and reopen your terminal.' },
      unauthorized: { q: 'Error 401', a: 'The key was copied incompletely or has been disabled.' },
      balance: { q: 'Insufficient balance or no available model', a: 'Check your balance and the group of the key.' }
    }
  }
}
