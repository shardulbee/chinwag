import json, time, urllib.request
MODEL='mlx-community/Inkling-2-Mini-4bit'
def call(messages, tools=None):
    payload=dict(model=MODEL,messages=messages,stream=True,max_tokens=1024,temperature=0)
    if tools: payload['tools']=tools
    request=urllib.request.Request('http://127.0.0.1:8001/v1/chat/completions',data=json.dumps(payload).encode(),headers={'Content-Type':'application/json'})
    start=time.monotonic(); first=None; content=''; reasoning=''; calls={}; chunks=0
    with urllib.request.urlopen(request,timeout=1800) as response:
        for line in response:
            if not line.startswith(b'data: '): continue
            value=line[6:].strip()
            if value==b'[DONE]': break
            event=json.loads(value)
            if 'error' in event: raise RuntimeError(event)
            for choice in event.get('choices',[]):
                delta=choice.get('delta',{})
                if first is None: first=time.monotonic()-start
                content+=delta.get('content') or ''
                reasoning+=delta.get('reasoning_content') or ''
                for tool in delta.get('tool_calls',[]):
                    item=calls.setdefault(tool['index'],{'id':'','type':'function','function':{'name':'','arguments':''}})
                    if tool.get('id'): item['id']=tool['id']
                    for key in ('name','arguments'): item['function'][key]+=tool.get('function',{}).get(key) or ''
                chunks+=1
    result={'role':'assistant','content':content}
    if calls: result['tool_calls']=list(calls.values())
    print(json.dumps({'seconds':round(time.monotonic()-start,2),'first_chunk_seconds':first,'chunks':chunks,'response':result,'reasoning_chars':len(reasoning)}),flush=True)
    return result
hello=call([{'role':'user','content':'Reply with just: hello'}])
assert hello['content'].strip(),hello
messages=[{'role':'user','content':'Use the add tool to calculate 17 + 25, then report the result. You must call the tool.'}]
tools=[{'type':'function','function':{'name':'add','description':'Add two integers','parameters':{'type':'object','properties':{'a':{'type':'integer'},'b':{'type':'integer'}},'required':['a','b']}}}]
result=call(messages,tools)
assert result.get('tool_calls'), 'No tool call produced'
messages.append(result)
for tool in result['tool_calls']:
    assert tool['function']['name']=='add'
    args=json.loads(tool['function']['arguments'])
    messages.append({'role':'tool','tool_call_id':tool['id'],'content':str(args['a']+args['b'])})
final=call(messages,tools)
assert '42' in final['content'],final
print('PASS: streamed completion + structured tool call + tool-result followup',flush=True)
