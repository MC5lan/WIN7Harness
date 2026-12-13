const fs = require('fs');
const file = 'internal/webchat/web/app.js';
let s = fs.readFileSync(file, 'utf8');
const names = ['settingsModelHTML', 'settingsLookHTML', 'settingsPermHTML', 'settingsAutoHTML', 'settingsNetworkHTML', 'settingsBudgetHTML', 'settingsToolsHTML'];
for (const n of names) {
  const i = s.indexOf('function ' + n + '(');
  if (i < 0) throw new Error('missing ' + n);
  const candidates = [
    s.indexOf('\nfunction ', i + 1),
    s.indexOf('\nconst ', i + 1),
    s.indexOf('\nlet ', i + 1),
    s.indexOf('\n// ', i + 1),
    s.length
  ].filter(x => x > i);
  const next = Math.min.apply(null, candidates);
  const end = s.lastIndexOf('}', next) + 1;
  if (end <= i) throw new Error('end missing ' + n);
  const t = fs.readFileSync('tmp-new-' + n + '.txt', 'utf8').replace(/\r\n/g, '\n').replace(/\n+$/, '');
  s = s.slice(0, i) + t + s.slice(end);
}
const helpers = fs.readFileSync('tmp-new-helpers.txt', 'utf8').replace(/\r\n/g, '\n').replace(/\n+$/, '');
const k = s.indexOf('function settingsModelHTML(');
s = s.slice(0, k) + helpers + '\n' + s.slice(k);
fs.writeFileSync(file, s);
console.log('spliced');
