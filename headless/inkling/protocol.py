"""Inkling framing and text-only admission; no MLX imports."""
MODEL = 'mlx-community/Inkling-2-Mini-4bit'
TRANSITIONS = {
    'normal': [('<|message_model|>', 'header'), ('<|end_message|>', 'normal')],
    'header': [('<|content_thinking|>', 'reasoning'), ('<|content_text|>', 'normal'), ('<|content_invoke_tool_json|>', 'tool')],
    'reasoning': [('<|end_message|>', 'normal')],
    'tool': [('<|end_message|>', 'normal')],
}


def validate(body):
    if not isinstance(body, dict) or body.get('model') != MODEL:
        raise ValueError('Only the configured Inkling model is supported')
    allowed = {'model', 'messages', 'tools', 'tool_choice', 'stream', 'stream_options', 'temperature', 'top_p', 'max_tokens', 'max_completion_tokens', 'stop', 'seed', 'presence_penalty', 'frequency_penalty', 'parallel_tool_calls', 'reasoning_effort'}
    if body.keys() - allowed:
        raise ValueError('Unsupported request fields: ' + ', '.join(sorted(body.keys() - allowed)))
    messages = body.get('messages')
    if not isinstance(messages, list) or not messages:
        raise ValueError('messages must be a nonempty list')
    for message in messages:
        if not isinstance(message, dict):
            raise ValueError('Invalid message')
        content = message.get('content')
        if isinstance(content, list) and all(isinstance(part, dict) and part.get('type') == 'text' and isinstance(part.get('text'), str) for part in content):
            message['content'] = '\n'.join(part['text'] for part in content)
        elif content is not None and not isinstance(content, str):
            raise ValueError('Only text content is supported')
    limit = body.pop('max_completion_tokens', body.get('max_tokens', 4096))
    if not isinstance(limit, int) or isinstance(limit, bool) or not 1 <= limit <= 8192:
        raise ValueError('max_tokens must be between 1 and 8192')
    body['max_tokens'] = limit
    return body
