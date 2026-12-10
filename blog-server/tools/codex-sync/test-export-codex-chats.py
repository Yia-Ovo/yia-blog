import importlib.util
import os
from pathlib import Path
import unittest

spec=importlib.util.spec_from_file_location('exporter',Path(__file__).with_name('export-codex-chats.py'))
exporter=importlib.util.module_from_spec(spec)
spec.loader.exec_module(exporter)


class ExportTests(unittest.TestCase):
    def test_catalog_name_is_authoritative_without_new_messages(self):
        root = str(Path('yia-blog').resolve())
        summary = {'id': 'fixture-title-only-thread', 'cwd': root, 'updatedAt': 100, 'name': 'Renamed in desktop', 'preview': 'original question'}
        thread = {'id': summary['id'], 'cwd': root, 'updatedAt': 100, 'name': 'Old rollout name', 'turns': [
            {'items': [{'id': 'fixture-original-user', 'type': 'userMessage', 'content': [{'type': 'text', 'text': 'original question'}]}]},
        ]}
        class Fake:
            def call(self, method, params):
                if method == 'thread/list': return {'data': [] if params['archived'] else [summary], 'nextCursor': None}
                if method == 'thread/read': return {'thread': thread}
                raise AssertionError('Unexpected export method: ' + method)
        result, skipped = exporter.export(Fake(), {os.path.normcase(root): 'yia-blog'}, [])
        self.assertEqual(skipped, 0)
        self.assertEqual(result['threads'][0]['title'], summary['name'])
        self.assertEqual(result['threads'][0]['updated_at'], exporter.utc_time(100))
        self.assertEqual(result['threads'][0]['messages'][0]['id'], 'fixture-original-user')
        self.assertEqual(thread['name'], 'Old rollout name')

    def test_title_fallbacks_keep_legacy_export_compatible(self):
        for thread, summary, wanted in (
            ({'name': 'Read name'}, {}, 'Read name'),
            ({'name': 'Read name'}, {'name': '  ', 'preview': 'Preview'}, 'Read name'),
            ({'preview': 'Read preview'}, {'name': None, 'preview': 'Catalog preview'}, 'Catalog preview'),
            ({'name': 123, 'preview': 'Read preview'}, {'name': []}, 'Read preview'),
            ({}, {}, 'Codex conversation'),
        ):
            with self.subTest(thread=thread, summary=summary):
                self.assertEqual(exporter.thread_title(thread, summary=summary), wanted)

    def test_authoritative_title_is_bounded_and_redacted(self):
        secret = 'fixture-title-secret-1234567890'
        title = exporter.thread_title({'name': 'old'}, [secret], {'name': 'Current ' + secret + ' ' + '界' * 250})
        self.assertNotIn(secret, title)
        self.assertIn('[凭据已隐藏]', title)
        self.assertLessEqual(len(title), 200)
        self.assertNotIn('abcdefghijklmnopqrstuvw', exporter.thread_title({'name': 'api_key=abcdefghijklmnopqrstuvw'}))

    def test_secret_crossing_title_limit_is_redacted_before_truncation(self):
        secret = 'fixture-cross-title-secret-1234567890'
        title = exporter.thread_title({}, [secret], {'name': 'x' * 190 + secret})
        self.assertEqual(title, 'x' * 190 + '[凭据已隐藏]')
        self.assertNotIn(secret[:10], title)

    def test_only_user_and_agent_text_without_context_or_credentials(self):
        secret='test-provider-value-1234567890'
        thread={'updatedAt':1794052000,'turns':[{'items':[
            {'id':'system','type':'reasoning','text':'never export internal reasoning'},
            {'id':'tool','type':'commandExecution','aggregatedOutput':secret},
            {'id':'prompt','type':'userMessage','content':[{'type':'text','text':'<environment_context>secret context</environment_context>问题 '+secret},{'type':'image','url':secret}]},
            {'id':'instructions','type':'userMessage','content':[{'type':'text','text':'# AGENTS.md instructions\n<INSTRUCTIONS>never export guide</INSTRUCTIONS>'}]},
            {'id':'reply','type':'agentMessage','text':'回答 api_key=abcdefghijklmnopqrstuvw'},
        ]}]}
        messages=exporter.text_messages(thread,[secret])
        self.assertEqual([m['role'] for m in messages],['user','assistant'])
        self.assertNotIn(secret,str(messages));self.assertNotIn('secret context',str(messages))
        self.assertNotIn('abcdefghijklmnopqrstuvw',str(messages))

    def test_workspace_checked_again_after_read(self):
        root=str(Path('yia-blog').resolve())
        class Fake:
            def call(self,method,params):
                if method=='thread/list':return {'data':[{'id':'12345678-1234-1234-1234-123456789012','cwd':root,'updatedAt':1}], 'nextCursor':None}
                return {'thread':{'cwd':str(Path('other-project').resolve()),'updatedAt':1,'turns':[]}}
        with self.assertRaises(RuntimeError):exporter.export(Fake(),{os.path.normcase(root):'yia-blog'},[],selected=[])


if __name__=='__main__':unittest.main()
