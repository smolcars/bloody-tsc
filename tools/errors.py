"""Groups the errors of `blood check --all-errors` from stdin. Argument: how many examples of each."""
import re,sys,collections
text=sys.stdin.read()
items=re.split(r'(?m)^(?=\[(?:check|load|lint)\] (?:rejected|unsupported))',text)
seen=set(); groups=collections.OrderedDict()
for it in items:
    m=re.match(r'\[(\w+)\] (?:rejected|unsupported) (\w+): (.*)',it)
    if not m: continue
    if it in seen: continue
    seen.add(it)
    msg=m.group(3)
    loc=re.search(r' at (\S+?:\d+(?::\d+)?)',it)
    code=[l for l in it.splitlines()[1:] if re.match(r'\s*\d+ \|',l)]
    norm=re.sub(r'\([^()]*\) at .*','',msg); norm=re.sub(r'`[^`]*`','`_`',norm)[:110]
    groups.setdefault((m.group(2),norm),[]).append((loc.group(1) if loc else '?',msg.split(' at ')[0][:230],code[0].strip()[:230] if code else ''))
n=int(sys.argv[1]) if len(sys.argv)>1 else 2
total=sum(map(len,groups.values()))
for k,v in sorted(groups.items(),key=lambda kv:-len(kv[1])):
    print(f'== {len(v)} x {k[0]}: {k[1]}')
    for loc,msg,code in v[:n]: print('   ',loc,'\n       ',msg,'\n       ',code)
print('total',total)
if not total: print(text[-1500:])
