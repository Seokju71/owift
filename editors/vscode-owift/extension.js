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
    PATH: `${path.join(os.homedir(), '.owift', 'bin')}:${path.join(os.homedir(), '.local', 'bin')}:/opt/homebrew/bin:/usr/local/bin:${path.join(os.homedir(), 'go', 'bin')}:${process.env.PATH || ''}`,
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
}

function deactivate() {}

module.exports = {
  activate,
  deactivate,
};
