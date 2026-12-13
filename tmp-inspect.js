const fs = require('fs');
const s = fs.readFileSync('internal/webchat/web/app.js', 'utf8');
const i = s.indexOf('<select id="s_modelList"');
console.log(JSON.stringify(s.slice(i, i + 300)));
