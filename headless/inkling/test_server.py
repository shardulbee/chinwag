import unittest
from inkling_parser import parse_tool_call
from protocol import MODEL, validate

class ProtocolTests(unittest.TestCase):
    def test_text_blocks_and_token_limit(self):
        body = validate({'model': MODEL, 'messages': [{'role': 'user', 'content': [{'type': 'text', 'text': 'hello'}]}], 'max_completion_tokens': 16})
        self.assertEqual(body['messages'][0]['content'], 'hello')
        self.assertEqual(body['max_tokens'], 16)

    def test_rejects_model_adapter_remote_media_and_bad_limits(self):
        base = {'model': MODEL, 'messages': [{'role': 'user', 'content': 'hi'}]}
        for change in ({'model': 'other'}, {'adapters': '/tmp/other'}, {'draft_model': 'other'}, {'max_tokens': -1}, {'max_tokens': True}, {'messages': []}, {'messages': [{'role': 'user', 'content': [{'type': 'image_url', 'image_url': {'url': 'http://example.com'}}]}]}):
            with self.subTest(change=change), self.assertRaises(ValueError):
                validate({**base, **change})

    def test_tool_parser(self):
        calls = parse_tool_call('add<|content_invoke_tool_json|>{"name":"add","args":{"a":17,"b":25}}')
        self.assertEqual(calls, [{'name': 'add', 'arguments': {'a': 17, 'b': 25}}])
        self.assertEqual(parse_tool_call('<|content_thinking|>not a call'), [])
        with self.assertRaises(ValueError):
            parse_tool_call('x<|content_invoke_tool_json|>{"name":"x","args":[]}')

if __name__ == '__main__':
    unittest.main()
