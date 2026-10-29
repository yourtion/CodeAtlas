import json,os,pathlib,subprocess,tempfile,uuid,urllib.request,hashlib
base=pathlib.Path(tempfile.mkdtemp(prefix='codeatlas-wp2-live-',dir='/private/tmp'))
root=base/'source';root.mkdir();results=base/'results';results.mkdir()
cli=pathlib.Path('/Users/yourtionguo/codes/open/CodeAtlas/bin/cli')
def git(*args):
 return subprocess.check_output(['git','-C',str(root),'-c','user.name=CodeAtlas Test','-c','user.email=test@example.invalid','-c','commit.gpgsign=false','-c','core.autocrlf=false','-c','core.hooksPath=/dev/null',*args],stderr=subprocess.DEVNULL,text=True).strip()
def run(label,*args,success=True):
 p=subprocess.run([str(cli),*args],capture_output=True,text=True,timeout=240)
 (results/(label+'.stdout')).write_text(p.stdout);(results/(label+'.stderr')).write_text(p.stderr)
 assert (p.returncode==0)==success,(label,p.returncode,p.stdout,p.stderr)
 return p
opener=urllib.request.build_opener(urllib.request.ProxyHandler({}))
def get(path):
 with opener.open('http://127.0.0.1:18089'+path,timeout=10) as response:return json.load(response)
git('init');original=b'package sample\r\n// committed\r\nfunc Entry(){ Helper() }\r\nfunc Helper(){}\r\n'
(root/'main.go').write_bytes(original);(root/'go.mod').write_text('module example.invalid/live\n\ngo 1.25\n');git('add','.');git('commit','-m','A');a=git('rev-parse','HEAD')
(root/'main.go').write_text('package sample\nfunc Dirty(){}\n')
rid=str(uuid.uuid4());copyid=str(uuid.uuid4());scopefile=results/'scope-a.json';copyscope=results/'scope-copy.json'
for label,repo,name,output in [('a',rid,'wp2-live-a',scopefile),('copy',copyid,'wp2-live-copy',copyscope)]:
 p=run('index-'+label,'index','--path',str(root),'--commit',a,'--repo-id',repo,'--name',name,'--api-url','http://127.0.0.1:18089','--scope-output',str(output),'--workers','1','--batch-size','20','--timeout','180s')
 assert 'Status: success' in p.stdout,p.stdout
scope=json.loads(scopefile.read_text())[0]
q=urllib.parse.urlencode({'generation':scope['generation'],'revision':scope['revision']})
files=get('/api/v1/repositories/'+rid+'/files?'+q);assert files['files'][0]['source_ref']['revision_status']=='git_content_verified'
assert files['files'][0]['checksum']==hashlib.sha256(original).hexdigest()
(results/'files-a.json').write_text(json.dumps(files,indent=2))
combined=results/'scopes.json';combined.write_text(json.dumps(json.loads(scopefile.read_text())+json.loads(copyscope.read_text())))
p=run('ask-a','ask','--question','Entry','--api-url','http://127.0.0.1:18089','--scopes-file',str(combined),'--mode','keyword','--include-source','--json')
answer=json.loads(p.stdout);assert len(answer['scopes'])==2 and len(answer['blocks'])>=2,answer
assert all(b['symbol']['source_ref']['revision_status']=='git_content_verified' for b in answer['blocks'])
assert all('Dirty' not in b['symbol']['name'] for b in answer['blocks'])
symbol=answer['blocks'][0]['symbol']['symbol_id'];run('impact-a','impact','--symbol',symbol,'--api-url','http://127.0.0.1:18089','--scopes-file',str(combined),'--json')
(root/'main.go').write_bytes(original+b'// B\r\n');(root/'main.go').rename(root/'renamed.go');git('add','-A');git('commit','-m','B');b=git('rev-parse','HEAD')
run('index-b','index','--path',str(root),'--commit',b,'--repo-id',rid,'--name','wp2-live-a','--api-url','http://127.0.0.1:18089','--scope-output',str(results/'scope-b.json'),'--workers','1','--batch-size','20','--timeout','180s')
run('ask-stale','ask','--question','Entry','--api-url','http://127.0.0.1:18089','--scopes-file',str(scopefile),'--mode','keyword','--json',success=False)
new=json.loads((results/'scope-b.json').read_text())[0];assert new['generation']!=scope['generation']
newfiles=get('/api/v1/repositories/'+rid+'/files?'+urllib.parse.urlencode({'generation':new['generation'],'revision':new['revision']}));assert [f['path'] for f in newfiles['files']]==['renamed.go']
(results/'files-b.json').write_text(json.dumps(newfiles,indent=2))
(results/'summary.json').write_text(json.dumps({'status':'passed','revision_a':a,'revision_b':b,'repo_a':rid,'repo_copy':copyid,'old_generation':scope['generation'],'new_generation':new['generation'],'model':'qwen3-embedding:0.6b','dimensions':1024,'dirty_worktree_isolation':True,'two_repos_same_input':True,'rename_reindex':True,'old_scope_rejected':True},indent=2))
pathlib.Path('/private/tmp/codeatlas-wp2-final-live-path.txt').write_text(str(base))
print(str(results))
