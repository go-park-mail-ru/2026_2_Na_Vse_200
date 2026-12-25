// Хук PostToolUse: после каждого Edit/Write Claude форматирует изменённый файл.
// .go → gofmt -w; .js/.ts → eslint --fix (если eslint установлен во frontend/).
// Claude Code передаёт на stdin JSON с полем tool_input.file_path.
const { execFileSync } = require('child_process');
const path = require('path');
const fs = require('fs');

let input = '';
process.stdin.on('data', (chunk) => (input += chunk));
process.stdin.on('end', () => {
  let file;
  try {
    file = JSON.parse(input).tool_input?.file_path;
  } catch {
    return;
  }
  if (!file || !fs.existsSync(file)) return;

  try {
    if (file.endsWith('.go')) {
      execFileSync('gofmt', ['-w', file], { stdio: 'ignore' });
    } else if (/\.(js|ts)$/.test(file) && file.includes('frontend')) {
      const eslint = path.join('frontend', 'node_modules', '.bin', 'eslint');
      if (fs.existsSync(eslint) || fs.existsSync(eslint + '.cmd')) {
        execFileSync(process.platform === 'win32' ? eslint + '.cmd' : eslint, ['--fix', file], {
          stdio: 'ignore',
          shell: process.platform === 'win32',
        });
      }
    }
  } catch {
    // Ошибки линтера не блокируют работу — Claude увидит их при `npm run lint`.
  }
});
