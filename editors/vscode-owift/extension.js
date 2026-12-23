const vscode = require('vscode');
const cp = require('child_process');
const fs = require('fs');
const os = require('os');
const path = require('path');

let outputChannel;
let diagnosticCollection;
let owiftTerminal;

/**
 * Quote a shell argument safely for bash/zsh.
 * @param {string} arg
 * @returns {string}
 */
function shellQuote(arg) {
  if (/^[A-Za-z0-9_./:-]+$/.test(arg)) {
    return arg;
  }
  return `'${arg.replace(/'/g, `'\\''`)}'`;
}

/**
 * Walk up from startDir to find a directory containing owift.toml.
 * @param {string} startDir
 * @returns {string|null}
 */
function findProjectRoot(startDir) {
  let cur = startDir;
  while (cur) {
    if (fs.existsSync(path.join(cur, 'owift.toml'))) {
      return cur;
    }
    const parent = path.dirname(cur);
    if (parent === cur) {
      break;
    }
    cur = parent;
  }
  return null;
}

/**
 * Resolve the target mode (project vs single file) and working directory.
 * @returns {{ workDir: string, targetArg: string|null, label: string } | null}
 */
function resolveTarget() {
  const editor = vscode.window.activeTextEditor;
  const activeFile = editor && editor.document && !editor.document.isUntitled
    ? editor.document.uri.fsPath
    : null;

  let startDir = null;
  if (activeFile) {
    startDir = path.dirname(activeFile);
  } else if (vscode.workspace.workspaceFolders && vscode.workspace.workspaceFolders.length > 0) {
    startDir = vscode.workspace.workspaceFolders[0].uri.fsPath;
  }

  if (!startDir) {
    vscode.window.showErrorMessage('Save an .ow file or open a workspace with owift.toml first.');
    return null;
  }

  const projectRoot = findProjectRoot(startDir);
  if (projectRoot) {
    return {
      workDir: projectRoot,
      targetArg: null,
      label: `${path.basename(projectRoot)} (owift.toml)`,
    };
  }

  if (!activeFile || !activeFile.endsWith('.ow')) {
    vscode.window.showErrorMessage('Open an .ow file or a project containing owift.toml.');
    return null;
  }

  return {
    workDir: path.dirname(activeFile),
    targetArg: activeFile,
    label: path.basename(activeFile),
  };
}

/**
 * Find the owift binary path.
 * @param {string} workDir
 * @returns {string}
 */
function findOwiftBinary(workDir) {
  const configured = vscode.workspace.getConfiguration('owift').get('executablePath', '').trim();
  if (configured) {
    return configured;
  }

  // Check ancestor bin/owift
  let cur = workDir;
  while (cur) {
    const candidate = path.join(cur, 'bin', 'owift');
    if (fs.existsSync(candidate)) {
      return candidate;
    }
    const parent = path.dirname(cur);
    if (parent === cur) {
      break;
    }
    cur = parent;
  }

  // Check workspace folders bin/owift
  for (const folder of vscode.workspace.workspaceFolders || []) {
    const candidate = path.join(folder.uri.fsPath, 'bin', 'owift');
    if (fs.existsSync(candidate)) {
      return candidate;
    }
  }

  const common = [
    path.join(os.homedir(), '.owift', 'bin', 'owift'),
    path.join(os.homedir(), '.local', 'bin', 'owift'),
    path.join(os.homedir(), 'go', 'bin', 'owift'),
    '/opt/homebrew/bin/owift',
    '/usr/local/owift/bin/owift',
    '/usr/local/bin/owift',
  ];
  for (const candidate of common) {
    if (fs.existsSync(candidate)) {
      return candidate;
    }
  }

  return 'owift';
}

/**
 * Parse owift diagnostics into VS Code's Problems panel.
 * @param {string} output
 * @param {string} workDir
 */
function updateDiagnostics(output, workDir) {
  diagnosticCollection.clear();
  const byFile = new Map();
  const diagRe = /^(.+?\.ow):(\d+):(\d+):\s*(error|warning)(?:\s*\[[^\]]+\])?:\s*(.+)$/gim;

  let match;
  while ((match = diagRe.exec(output)) !== null) {
    const rawFile = match[1].trim();
    const line = Math.max(0, parseInt(match[2], 10) - 1);
    const col = Math.max(0, parseInt(match[3], 10) - 1);
    const severity = match[4].toLowerCase() === 'warning'
      ? vscode.DiagnosticSeverity.Warning
      : vscode.DiagnosticSeverity.Error;
    const message = match[5].trim();

    const absPath = path.isAbsolute(rawFile) ? rawFile : path.resolve(workDir, rawFile);
    const range = new vscode.Range(line, col, line, col + 1);
    const diag = new vscode.Diagnostic(range, message, severity);
    diag.source = 'owift';

    if (!byFile.has(absPath)) {
      byFile.set(absPath, []);
    }
    byFile.get(absPath).push(diag);
  }

  for (const [filePath, diags] of byFile.entries()) {
    diagnosticCollection.set(vscode.Uri.file(filePath), diags);
  }
}

/**
 * Run an owift command and stream output to the Owift OutputChannel.
 * @param {string} title
 * @param {string} owiftBin
 * @param {string[]} args
 * @param {string} workDir
 * @returns {Promise<{ code: number, stdout: string, stderr: string }>}
 */
function runInOutput(title, owiftBin, args, workDir) {
  outputChannel.clear();
  outputChannel.show(true);
  outputChannel.appendLine(`[${title}] ${owiftBin} ${args.join(' ')}`);
  outputChannel.appendLine(`Working directory: ${workDir}\n`);

  const env = {
    ...process.env,
    PATH: `/usr/local/owift/bin:${path.join(os.homedir(), '.owift', 'bin')}:${path.join(os.homedir(), '.local', 'bin')}:/opt/homebrew/bin:/usr/local/bin:${path.join(os.homedir(), 'go', 'bin')}:${process.env.PATH || ''}`,
  };

  return new Promise((resolve) => {
    const child = cp.spawn(owiftBin, args, { cwd: workDir, env });
    let stdout = '';
    let stderr = '';

    child.stdout.on('data', (chunk) => {
      const text = chunk.toString();
      stdout += text;
      outputChannel.append(text);
    });

    child.stderr.on('data', (chunk) => {
      const text = chunk.toString();
      stderr += text;
      outputChannel.append(text);
    });

    child.on('error', (err) => {
      outputChannel.appendLine(`\nFailed to start owift: ${err.message}`);
      vscode.window.showErrorMessage(`Failed to run owift: ${err.message}`);
      resolve({ code: 1, stdout, stderr: stderr + err.message });
    });

    child.on('close', (code) => {
      const exitCode = code ?? 1;
      updateDiagnostics(`${stdout}\n${stderr}`, workDir);
      outputChannel.appendLine(`\n[Done] exit ${exitCode}`);
      resolve({ code: exitCode, stdout, stderr });
    });
  });
}

/**
 * Run an owift command in a reusable Owift Integrated Terminal.
 * @param {string} owiftBin
 * @param {string[]} args
 * @param {string} workDir
 */
function runInTerminal(owiftBin, args, workDir) {
  if (!owiftTerminal || owiftTerminal.exitStatus !== undefined) {
    owiftTerminal = vscode.window.createTerminal({
      name: 'Owift',
      cwd: workDir,
    });
  }
  owiftTerminal.show(true);
  const cmd = [owiftBin, ...args].map(shellQuote).join(' ');
  owiftTerminal.sendText(`cd ${shellQuote(workDir)} && ${cmd}`);
}

/**
 * @param {vscode.ExtensionContext} context
 */
function activate(context) {
  outputChannel = vscode.window.createOutputChannel('Owift');
  diagnosticCollection = vscode.languages.createDiagnosticCollection('owift');
  context.subscriptions.push(outputChannel, diagnosticCollection);

  context.subscriptions.push(
    vscode.window.onDidCloseTerminal((term) => {
      if (term === owiftTerminal) {
        owiftTerminal = undefined;
      }
    })
  );

  const register = (id, handler) => {
    context.subscriptions.push(
      vscode.commands.registerCommand(id, async () => {
        await vscode.workspace.saveAll(false);
        const target = resolveTarget();
        if (!target) {
          return;
        }
        const owiftBin = findOwiftBinary(target.workDir);
        await handler(owiftBin, target);
      })
    );
  };

  register('owift.run', async (owiftBin, target) => {
    const args = ['run'];
    if (target.targetArg) {
      args.push(target.targetArg);
    }
    runInTerminal(owiftBin, args, target.workDir);
  });

  register('owift.build', async (owiftBin, target) => {
    const args = ['build'];
    if (target.targetArg) {
      args.push(target.targetArg);
    }
    await runInOutput(`Build: ${target.label}`, owiftBin, args, target.workDir);
  });

  register('owift.buildRelease', async (owiftBin, target) => {
    const args = ['build', '--release'];
    if (target.targetArg) {
      args.push(target.targetArg);
    }
    await runInOutput(`Build (Release): ${target.label}`, owiftBin, args, target.workDir);
  });

  register('owift.runApp', async (owiftBin, target) => {
    const args = ['build', '--app'];
    if (target.targetArg) {
      args.push(target.targetArg);
    }
    const res = await runInOutput(`Build & Run App: ${target.label}`, owiftBin, args, target.workDir);
    if (res.code !== 0) {
      return;
    }
    const match = res.stdout.match(/^Built:\s*(.+\.app)\s*$/m);
    if (match) {
      const appPath = path.isAbsolute(match[1]) ? match[1] : path.resolve(target.workDir, match[1]);
      outputChannel.appendLine(`Opening: ${appPath}`);
      cp.spawn('open', [appPath], { cwd: target.workDir, detached: true, stdio: 'ignore' }).unref();
    } else {
      vscode.window.showWarningMessage('App bundle built, but could not determine .app path from output.');
    }
  });

  register('owift.check', async (owiftBin, target) => {
    const args = ['check'];
    if (target.targetArg) {
      args.push(target.targetArg);
    }
    await runInOutput(`Check: ${target.label}`, owiftBin, args, target.workDir);
  });

  register('owift.clean', async (owiftBin, target) => {
    await runInOutput(`Clean: ${target.label}`, owiftBin, ['clean'], target.workDir);
  });

  if (vscode.workspace.getConfiguration('owift').get('enableLSP', true)) {
    startLSPClient(context);
  }
}

let lspClient = null;

function startLSPClient(context) {
  const workDir = (vscode.workspace.workspaceFolders && vscode.workspace.workspaceFolders.length > 0)
    ? vscode.workspace.workspaceFolders[0].uri.fsPath
    : os.homedir();
  const owiftBin = findOwiftBinary(workDir);

  let proc;
  try {
    proc = cp.spawn(owiftBin, ['lsp'], { cwd: workDir, stdio: ['pipe', 'pipe', 'pipe'] });
  } catch (err) {
    outputChannel.appendLine(`[owift-lsp] Failed to start: ${err.message}`);
    return;
  }

  let nextId = 1;
  const pending = new Map();
  let recvBuf = Buffer.alloc(0);

  const sendRaw = (obj) => {
    if (!proc || proc.killed || !proc.stdin.writable) return;
    const payload = Buffer.from(JSON.stringify(obj), 'utf8');
    const header = Buffer.from(`Content-Length: ${payload.length}\r\n\r\n`, 'utf8');
    proc.stdin.write(Buffer.concat([header, payload]));
  };

  const sendRequest = (method, params) => new Promise((resolve) => {
    const id = nextId++;
    pending.set(id, resolve);
    sendRaw({ jsonrpc: '2.0', id, method, params });
    setTimeout(() => {
      if (pending.has(id)) {
        pending.delete(id);
        resolve(null);
      }
    }, 3000);
  });

  const sendNotification = (method, params) => {
    sendRaw({ jsonrpc: '2.0', method, params });
  };

  proc.stdout.on('data', (chunk) => {
    recvBuf = Buffer.concat([recvBuf, chunk]);
    while (true) {
      const headerEnd = recvBuf.indexOf('\r\n\r\n');
      if (headerEnd === -1) break;
      const headerStr = recvBuf.slice(0, headerEnd).toString('utf8');
      const m = /Content-Length:\s*(\d+)/i.exec(headerStr);
      if (!m) {
        recvBuf = recvBuf.slice(headerEnd + 4);
        continue;
      }
      const contentLen = parseInt(m[1], 10);
      const totalLen = headerEnd + 4 + contentLen;
      if (recvBuf.length < totalLen) break;
      const bodyStr = recvBuf.slice(headerEnd + 4, totalLen).toString('utf8');
      recvBuf = recvBuf.slice(totalLen);

      let msg;
      try { msg = JSON.parse(bodyStr); } catch { continue; }
      if (msg.id !== undefined && pending.has(msg.id)) {
        const resolve = pending.get(msg.id);
        pending.delete(msg.id);
        resolve(msg.result ?? null);
      } else if (msg.method === 'textDocument/publishDiagnostics' && msg.params) {
        const uri = vscode.Uri.parse(msg.params.uri);
        const diags = (msg.params.diagnostics || []).map((d) => {
          const range = new vscode.Range(
            d.range.start.line, d.range.start.character,
            d.range.end.line, d.range.end.character
          );
          const sev = d.severity === 2 ? vscode.DiagnosticSeverity.Warning : vscode.DiagnosticSeverity.Error;
          const vd = new vscode.Diagnostic(range, d.message, sev);
          vd.source = 'owift';
          return vd;
        });
        diagnosticCollection.set(uri, diags);
      }
    }
  });

  proc.on('error', (err) => {
    outputChannel.appendLine(`[owift-lsp] Process error: ${err.message}`);
  });

  lspClient = { proc, sendRequest, sendNotification };

  // Initialize handshake
  sendRequest('initialize', {
    rootUri: vscode.Uri.file(workDir).toString(),
    rootPath: workDir,
  }).then(() => {
    sendNotification('initialized', {});
    for (const doc of vscode.workspace.textDocuments) {
      if (doc.languageId === 'owift') {
        sendNotification('textDocument/didOpen', {
          textDocument: {
            uri: doc.uri.toString(),
            languageId: 'owift',
            version: doc.version,
            text: doc.getText(),
          },
        });
      }
    }
  });

  const syncOpen = (doc) => {
    if (doc.languageId !== 'owift') return;
    sendNotification('textDocument/didOpen', {
      textDocument: { uri: doc.uri.toString(), languageId: 'owift', version: doc.version, text: doc.getText() },
    });
  };
  const syncChange = (e) => {
    if (e.document.languageId !== 'owift') return;
    sendNotification('textDocument/didChange', {
      textDocument: { uri: e.document.uri.toString(), version: e.document.version },
      contentChanges: [{ text: e.document.getText() }],
    });
  };
  const syncClose = (doc) => {
    if (doc.languageId !== 'owift') return;
    sendNotification('textDocument/didClose', { textDocument: { uri: doc.uri.toString() } });
  };

  context.subscriptions.push(
    vscode.workspace.onDidOpenTextDocument(syncOpen),
    vscode.workspace.onDidChangeTextDocument(syncChange),
    vscode.workspace.onDidCloseTextDocument(syncClose),
    vscode.languages.registerHoverProvider('owift', {
      async provideHover(doc, pos) {
        const res = await sendRequest('textDocument/hover', {
          textDocument: { uri: doc.uri.toString() },
          position: { line: pos.line, character: pos.character },
        });
        if (!res || !res.contents) return null;
        return new vscode.Hover(new vscode.MarkdownString(res.contents.value || ''));
      },
    }),
    vscode.languages.registerDefinitionProvider('owift', {
      async provideDefinition(doc, pos) {
        const res = await sendRequest('textDocument/definition', {
          textDocument: { uri: doc.uri.toString() },
          position: { line: pos.line, character: pos.character },
        });
        if (!res || !res.uri) return null;
        return new vscode.Location(
          vscode.Uri.parse(res.uri),
          new vscode.Range(res.range.start.line, res.range.start.character, res.range.end.line, res.range.end.character)
        );
      },
    }),
    vscode.languages.registerCompletionItemProvider('owift', {
      async provideCompletionItems(doc, pos) {
        const res = await sendRequest('textDocument/completion', {
          textDocument: { uri: doc.uri.toString() },
          position: { line: pos.line, character: pos.character },
        });
        if (!res || !res.items) return [];
        return res.items.map((it) => {
          const ci = new vscode.CompletionItem(it.label, it.kind || vscode.CompletionItemKind.Text);
          if (it.detail) ci.detail = it.detail;
          if (it.documentation) ci.documentation = it.documentation;
          return ci;
        });
      },
    }, '.', '<'),
    vscode.languages.registerCodeActionsProvider('owift', {
      async provideCodeActions(doc, range, ctx) {
        const res = await sendRequest('textDocument/codeAction', {
          textDocument: { uri: doc.uri.toString() },
          range: {
            start: { line: range.start.line, character: range.start.character },
            end: { line: range.end.line, character: range.end.character },
          },
          context: {
            diagnostics: (ctx.diagnostics || []).map((d) => ({
              range: {
                start: { line: d.range.start.line, character: d.range.start.character },
                end: { line: d.range.end.line, character: d.range.end.character },
              },
              severity: d.severity === vscode.DiagnosticSeverity.Warning ? 2 : 1,
              source: d.source || 'owift',
              message: d.message,
            })),
          },
        });
        if (!Array.isArray(res)) return [];
        return res.map((act) => {
          const ca = new vscode.CodeAction(act.title, vscode.CodeActionKind.QuickFix);
          if (act.edit && act.edit.changes) {
            const wsEdit = new vscode.WorkspaceEdit();
            for (const [u, edits] of Object.entries(act.edit.changes)) {
              const targetUri = vscode.Uri.parse(u);
              for (const ed of edits) {
                wsEdit.replace(
                  targetUri,
                  new vscode.Range(ed.range.start.line, ed.range.start.character, ed.range.end.line, ed.range.end.character),
                  ed.newText
                );
              }
            }
            ca.edit = wsEdit;
          }
          return ca;
        });
      },
    }),
    vscode.languages.registerDocumentFormattingEditProvider('owift', {
      async provideDocumentFormattingEdits(doc) {
        const res = await sendRequest('textDocument/formatting', {
          textDocument: { uri: doc.uri.toString() },
        });
        if (!Array.isArray(res)) return [];
        return res.map((ed) => vscode.TextEdit.replace(
          new vscode.Range(ed.range.start.line, ed.range.start.character, ed.range.end.line, ed.range.end.character),
          ed.newText
        ));
      },
    }),
    vscode.languages.registerDocumentSymbolProvider('owift', {
      async provideDocumentSymbols(doc) {
        const res = await sendRequest('textDocument/documentSymbol', {
          textDocument: { uri: doc.uri.toString() },
        });
        if (!Array.isArray(res)) return [];
        const convert = (item) => {
          const r = new vscode.Range(item.range.start.line, item.range.start.character, item.range.end.line, item.range.end.character);
          const sr = new vscode.Range(item.selectionRange.start.line, item.selectionRange.start.character, item.selectionRange.end.line, item.selectionRange.end.character);
          const sym = new vscode.DocumentSymbol(item.name, item.detail || '', item.kind || 12, r, sr);
          if (Array.isArray(item.children)) {
            sym.children = item.children.map(convert);
          }
          return sym;
        };
        return res.map(convert);
      },
    }),
    vscode.languages.registerSignatureHelpProvider('owift', {
      async provideSignatureHelp(doc, pos) {
        const res = await sendRequest('textDocument/signatureHelp', {
          textDocument: { uri: doc.uri.toString() },
          position: { line: pos.line, character: pos.character },
        });
        if (!res || !Array.isArray(res.signatures) || res.signatures.length === 0) return null;
        const sh = new vscode.SignatureHelp();
        sh.activeSignature = res.activeSignature || 0;
        sh.activeParameter = res.activeParameter || 0;
        sh.signatures = res.signatures.map((sig) => {
          const si = new vscode.SignatureInformation(sig.label);
          if (Array.isArray(sig.parameters)) {
            si.parameters = sig.parameters.map((p) => new vscode.ParameterInformation(p.label));
          }
          return si;
        });
        return sh;
      },
    }, '(', ',')
  );
}

function deactivate() {
  if (lspClient && lspClient.proc && !lspClient.proc.killed) {
    try {
      lspClient.sendNotification('exit', {});
      lspClient.proc.kill();
    } catch {}
  }
}

module.exports = {
  activate,
  deactivate,
};
