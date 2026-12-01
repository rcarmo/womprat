import {readFileSync,writeFileSync} from 'node:fs';

const args=process.argv.slice(2);
let webkitPath,gnutlsPath;
if(args[0]==='--gnutls'){
  if(args.length!==2)throw Error('Usage: relocate-webkit.mjs [<WebKit library> [--gnutls <libgnutls>]] | --gnutls <libgnutls>');
  gnutlsPath=args[1];
}else{
  webkitPath=args.shift();
  if(!webkitPath)throw Error('WebKit library path required');
  if(args[0]==='--gnutls'){
    if(args.length!==2)throw Error('GnuTLS library path required after --gnutls');
    gnutlsPath=args[1];
  }else if(args.length===1){
    gnutlsPath=args[0];
  }else if(args.length!==0){
    throw Error('Unexpected relocation arguments');
  }
}

const pending=new Map();
function relocate(path,original,replacement,label){
  const data=pending.get(path)??readFileSync(path);
  const needle=Buffer.from(original+'\0');
  let offset=0,matches=0;
  for(;;){
    const index=data.indexOf(needle,offset);
    if(index<0)break;
    matches++;
    offset=index+needle.length;
  }
  if(matches!==1)throw Error(`Expected exactly one ${label} string, found ${matches}`);
  const index=data.indexOf(needle);
  data.fill(0,index,index+needle.length);
  data.write(replacement,index);
  pending.set(path,data);
}

if(webkitPath){
  const before='/usr/lib/x86_64-linux-gnu/webkit2gtk-4.1';
  const after='/opt/womprat/usr/lib/webkit2gtk-4.1';
  for(const suffix of ['', '/injected-bundle/']){
    relocate(webkitPath,before+suffix,after+suffix,`WebKit ${suffix||'process'} directory`);
  }
}
if(gnutlsPath){
  relocate(gnutlsPath,'/etc/ssl/certs/ca-certificates.crt','/opt/womprat/etc/ca-bundle.crt','GnuTLS CA bundle');
}
for(const [path,data] of pending)writeFileSync(path,data);
