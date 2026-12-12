'use strict';
// Keep the original Chinese text for each node so switching languages never
// changes command output, user input, or values returned by the server.
(() => {
 const translations = {
  'asdf · 运行时工作台':'asdf · Runtime workspace', '本地开发环境':'Local development', '工作空间':'Workspace', '工具与版本':'Tools & versions', '操作日志':'Activity log', '环境信息':'Environment', '本机连接':'Local connection', '一个工作台，管理所有运行时。':'One workspace for all your runtimes.',
  '让每个项目，都运行在合适的版本上。':'Run every project with the right versions.', '＋ 添加插件':'＋ Add plugin', '当前项目':'Current project', '正在读取项目…':'Loading project…', '.tool-versions 自动解析':'Automatically resolves .tool-versions', '已添加工具':'Added tools', '统一管理的运行时插件':'Runtime plugins in one place', '已安装版本':'Installed versions', '随时切换，按需使用':'Switch versions as needed', '已配置工具':'Configured tools', '当前项目解析到的版本':'Versions resolved for this project', '运行时工具':'Runtime tools', '搜索工具…':'Search tools…', '搜索工具':'Search tools', '↻ 刷新':'↻ Refresh', '正在读取本机运行时…':'Loading local runtimes…', '从第一个工具开始':'Start with your first tool', '添加 nodejs、python 或 golang 插件，开始管理你的开发环境。':'Add the nodejs, python, or golang plugin to manage your development environment.', '添加插件':'Add plugin',
  '版本跟随项目，环境保持一致':'Keep versions consistent across your project', '“设为项目版本”会更新当前项目的版本配置文件。新打开的终端将按 asdf 的解析规则使用该版本。':'Setting a project version updates its version file. New terminals use that version according to asdf resolution rules.', '查看最近一次操作的命令、输出与执行结果。':'View the command, output, and result of the latest operation.', '暂无操作':'No activity yet', '在工具卡片中执行操作后，日志会显示在这里。':'Run an operation from a tool card to see its log here.', '当前工作台使用的本机配置。':'Local configuration used by this workspace.', '切换项目目录：停止服务后使用':'To change the project directory, stop the server and restart it with', '重新启动。':'.', '多语言运行时管理工作台':'Runtime management workspace', '在本机运行 · 由你掌控':'Runs locally · Under your control', '查看日志':'View log',
  '插件名称':'Plugin name', '例如 nodejs':'e.g. nodejs', '版本':'Version', '例如 22.0.0 或 latest':'e.g. 22.0.0 or latest', '重新加载版本列表':'Reload versions', '应用范围':'Scope', '当前用户（用户主目录）':'Current user (home directory)', '取消':'Cancel', '确认':'Confirm', '关闭':'Close', '浏览可安装插件':'Browse available plugins', '关闭插件列表':'Close plugin list', '从 asdf 插件索引中选择工具，直接添加到本机。':'Choose a tool from the asdf plugin index to add it locally.', '搜索插件名称或仓库…':'Search plugin names or repositories…', '搜索插件':'Search plugins', '重新加载':'Reload', '手动输入名称':'Enter name manually', '语言':'Language',
  '没有匹配的工具，请尝试其他名称。':'No matching tools. Try another name.', '版本待安装':'Version missing', '已配置':'Configured', '未配置':'Not configured', '当前生效版本':'Effective version', '尚未设置':'Not set', '选择已安装版本，为项目配置运行时':'Choose an installed version to configure this project', '查看可用版本':'View available versions', '生效中':'Active', '设为版本':'Set version', '卸载':'Uninstall', '尚未安装版本':'No versions installed', '＋ 安装版本':'＋ Install version', '更新插件':'Update plugin',
  'asdf 版本':'asdf version', '项目目录':'Project directory', '数据目录':'Data directory', '服务地址':'Server address', '添加工具插件':'Add tool plugin', '安装运行时版本':'Install runtime version', '设置生效版本':'Set effective version', '卸载运行时版本':'Uninstall runtime version', '更新工具插件':'Update tool plugin', '输入 asdf 插件名称，从插件索引中添加。首次使用需要网络连接。':'Enter an asdf plugin name to add it from the plugin index. The first use requires a network connection.', '此操作会删除该版本的本地安装文件。使用此版本的项目可能需要重新安装。':'This removes the local installation files for this version. Projects using it may need it reinstalled.', '将写入对应目录的版本配置文件。已有的环境变量覆盖仍然优先，请查看卡片上的实际生效版本与来源。':'This writes the version file in the selected directory. Environment variable overrides still take precedence; check the effective version and source on the card.', '确认卸载':'Confirm uninstall',
  '正在执行…':'Running…', '操作失败':'Operation failed', '操作完成':'Operation complete', '正在等待命令输出…':'Waiting for command output…', '暂无输出':'No output', '操作失败，请查看日志':'Operation failed; see the log', '操作失败，请在操作日志中查看原因。':'Operation failed. See the activity log for details.', '请选择列表中的具体版本，或输入 latest 安装最新稳定版。':'Choose a version from the list, or enter latest to install the latest stable release.', '正在加载插件索引，首次加载可能需要联网，请稍候…':'Loading the plugin index. The first load may require a network connection…', '没有匹配的插件，请换个关键词。':'No matching plugins. Try another search.', '已添加':'Added', '正在加载可安装版本…可直接使用 latest 安装最新稳定版。':'Loading available versions… Use latest to install the latest stable release.', '插件未返回版本列表，可使用 latest 或重试。':'The plugin returned no versions. Use latest or try again.'
 };
 const patterns = [
  [/^已安装版本 · (\d+)$/, 'Installed versions · $1'], [/^配置版本尚未安装：(.+)$/, 'Configured versions not installed: $1'],
  [/^工具：(.+) · 从远程仓库更新插件定义。$/, 'Tool: $1 · Update the plugin definition from its remote repository.'], [/^工具：(.+)$/, 'Tool: $1'],
  [/^读取环境失败：([\s\S]+)$/, 'Failed to load environment: $1'], [/^操作未启动：([\s\S]+)$/, 'Operation did not start: $1'], [/^无法获取操作状态：([\s\S]+)$/, 'Failed to get operation status: $1'],
  [/^正在执行 · ([\s\S]+)$/, 'Running · $1'], [/^操作完成 · ([\s\S]+)$/, 'Operation complete · $1'],
  [/^共 (\d+) 个插件，匹配 (\d+) 个$/, '$1 plugins, $2 matches'], [/^已加载 (\d+) 个版本。点击输入框浏览，输入关键词筛选；latest 表示最新稳定版。$/, '$1 versions loaded. Click the field to browse or type to filter; latest means the latest stable release.'],
  [/^(.+) 已添加$/, '$1 added'], [/^添加 (.+)$/, 'Add $1']
 ];
 const original = new WeakMap();
 const selector = document.getElementById('language-select');
 let language = 'en';
 try { if (localStorage.getItem('asdf-ui-language') === 'zh-CN') language = 'zh-CN'; } catch (_) { /* Storage can be disabled. */ }
 function english(value) {
  const trimmed = value.trim();
  let translated = translations[trimmed];
  if (!translated) for (const [pattern, replacement] of patterns) if (pattern.test(trimmed)) { translated = trimmed.replace(pattern, replacement); break; }
  return translated ? value.replace(trimmed, translated) : value;
 }
 function updateValue(node, attribute) {
  const current = attribute ? node.getAttribute(attribute) : node.nodeValue;
  if (!current) return;
  let values = original.get(node);
  if (!values) { values = {}; original.set(node, values); }
  const key = attribute || 'text';
  let entry = values[key];
  if (!entry || (current !== entry.rendered && current !== entry.source)) entry = {source:current};
  const next = language === 'en' ? english(entry.source) : entry.source;
  entry.rendered = next; values[key] = entry;
  if (next !== current) { if (attribute) node.setAttribute(attribute, next); else node.nodeValue = next; }
 }
 function update() {
  observer.disconnect();
  document.documentElement.lang = language;
  selector.value = language;
  const walker = document.createTreeWalker(document.documentElement, NodeFilter.SHOW_TEXT);
  while (walker.nextNode()) {
   const node = walker.currentNode;
   // API values and logs are deliberately left untouched.
   if (!node.parentElement.closest('script, style, pre, code, .source:not(.source-default), .catalog-info, #sidebar-version, #environment-details dd, .tool-name, .tool-kind, #job-command')) updateValue(node);
  }
  document.querySelectorAll('[placeholder], [aria-label]').forEach(el => { for (const attr of ['placeholder','aria-label']) if (el.hasAttribute(attr)) updateValue(el, attr); });
  observer.observe(document.documentElement, {subtree:true, childList:true, characterData:true, attributes:true, attributeFilter:['placeholder','aria-label']});
 }
 const observer = new MutationObserver(update);
 selector.addEventListener('change', () => { language = selector.value; try { localStorage.setItem('asdf-ui-language', language); } catch (_) {} update(); });
 update();
})();
