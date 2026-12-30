import base64
import copy
import importlib.util
import io
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import tempfile
import threading
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch


spec = importlib.util.spec_from_file_location('stdio_proxy', Path(__file__).with_name('stdio_proxy.py'))
proxy = importlib.util.module_from_spec(spec)
sys.modules[spec.name] = proxy
spec.loader.exec_module(proxy)


class RouterTests(unittest.TestCase):
    def setUp(self):
        self.router = proxy.Router()
        self.router.connect('phone-one')
        self.router.connect('phone-two')

    def initialize(self):
        request = self.request('desktop', 1, 'initialize', {'clientInfo': {'name': 'desktop'}, 'capabilities': {'experimentalApi': True}})
        self.router.backend({'id': request.packet['id'], 'result': {'userAgent': 'desktop-test'}})
        for client in ('phone-one', 'phone-two'):
            self.router.receive(client, {'id': 1, 'method': 'initialize', 'params': {}})

    def request(self, client, identity, method, params):
        actions = self.router.receive(client, {'id': identity, 'method': method, 'params': params})
        self.assertEqual(len(actions), 1)
        self.assertEqual(actions[0].target, 'backend')
        return actions[0]

    def subscribe(self, client, thread='thread-one', identity=2):
        request = self.request(client, identity, 'thread/resume', {'threadId': thread})
        self.router.backend({'id': request.packet['id'], 'result': {'thread': {'id': thread, 'cwd': 'test-only-root'}}})

    def test_colliding_ids_and_number_string_ids_restore_to_each_client(self):
        self.initialize()
        requests = [self.request(client, identity, 'thread/read', {'threadId': 'thread-one'})
                    for client, identity in (('desktop', 5), ('phone-one', 5), ('phone-two', 5), ('phone-one', '5'))]
        self.assertEqual(len({request.packet['id'] for request in requests}), 4)
        results = []
        for index in (3, 1, 0, 2):
            results.extend(self.router.backend({'id': requests[index].packet['id'], 'result': {'order': index}}))
        self.assertEqual([(action.target, action.packet['id']) for action in results],
                         [('phone-one', '5'), ('phone-one', 5), ('desktop', 5), ('phone-two', 5)])
        self.assertEqual(self.router.pending, {})

    def test_duplicate_pending_client_id_does_not_issue_another_rpc(self):
        self.initialize()
        first = self.request('phone-one', 3, 'thread/read', {'threadId': 'thread-one'})
        actions = self.router.receive('phone-one', {'id': 3, 'method': 'thread/read', 'params': {'threadId': 'thread-one'}})
        self.assertEqual(actions[0].target, 'phone-one')
        self.assertEqual(actions[0].packet['error']['code'], -32600)
        self.assertIn(first.packet['id'], self.router.pending)

    def test_desktop_initializes_once_and_bridge_waits_for_cached_result(self):
        phone = {'id': 9, 'method': 'initialize', 'params': {'clientInfo': {'name': 'bridge'}}}
        self.assertEqual(self.router.receive('phone-one', phone), [])
        original = {'id': 'desktop-init', 'method': 'initialize', 'params': {'clientInfo': {'name': 'desktop'}, 'capabilities': {'experimentalApi': True}}}
        request = self.router.receive('desktop', original)[0]
        self.assertEqual(request.packet['params'], original['params'])
        self.assertEqual(self.router.receive('desktop', {'id': 'desktop-repeat', 'method': 'initialize'}), [])
        result = {'userAgent': 'desktop-test', 'config': {'experimental': ['test-feature']}}
        actions = self.router.backend({'id': request.packet['id'], 'result': result})
        self.assertEqual({(action.target, action.packet['id']) for action in actions},
                         {('desktop', 'desktop-init'), ('desktop', 'desktop-repeat'), ('phone-one', 9)})
        self.assertTrue(all(action.packet['result'] == result for action in actions))
        repeated = self.router.receive('phone-two', {'id': 9, 'method': 'initialize', 'params': {}})
        self.assertEqual(repeated, [proxy.Action('phone-two', {'id': 9, 'result': result})])
        actions[0].packet['result']['config']['experimental'].append('mutated-copy')
        self.assertEqual(self.router.initialization_result, result)
        notification = {'method': 'initialized', 'params': {}}
        self.assertEqual(self.router.receive('phone-one', notification), [])
        self.assertEqual(self.router.receive('desktop', notification), [proxy.Action('backend', notification)])
        self.assertEqual(self.router.receive('desktop', notification), [])

    def test_failed_initialization_is_not_cached_and_does_not_expose_desktop_error_to_bridge(self):
        self.router.receive('phone-one', {'id': 1, 'method': 'initialize'})
        request = self.request('desktop', 1, 'initialize', {})
        error = {'code': -32603, 'message': 'private-test-only desktop detail'}
        actions = self.router.backend({'id': request.packet['id'], 'error': error})
        self.assertIsNone(self.router.initialization_result)
        phone = next(action for action in actions if action.target == 'phone-one')
        self.assertNotIn('private-test-only', json.dumps(phone.packet))
        self.assertEqual(self.request('desktop', 2, 'initialize', {}).target, 'backend')

    def test_turn_fields_and_client_message_identity_are_unchanged(self):
        self.initialize()
        self.subscribe('phone-one')
        params = {'threadId': 'thread-one', 'clientUserMessageId': 'test-request-id',
                  'input': [{'type': 'text', 'text': 'test-only prompt'}, {'type': 'localImage', 'path': 'test-only-image'}],
                  'approvalPolicy': 'on-request', 'sandboxPolicy': {'type': 'workspaceWrite', 'writableRoots': ['test-only-root'],
                  'networkAccess': False, 'excludeTmpdirEnvVar': True, 'excludeSlashTmp': True},
                  'model': 'test-only-model', 'effort': 'high', 'summary': 'auto'}
        original = {'jsonrpc': '2.0', 'id': 7, 'method': 'turn/start', 'params': params}
        before = copy.deepcopy(original)
        request = self.router.receive('phone-one', original)[0]
        self.assertEqual(request.packet, {**before, 'id': request.packet['id']})
        self.assertEqual(original, before)
        actions = self.router.backend({'id': request.packet['id'], 'result': {'turn': {'id': 'test-turn'}}})
        self.assertEqual(actions, [proxy.Action('phone-one', {'id': 7, 'result': {'turn': {'id': 'test-turn'}}})])

    def test_notifications_are_isolated_by_subscription_and_global_events_stay_on_desktop(self):
        self.initialize()
        self.subscribe('phone-one', 'thread-one')
        self.subscribe('phone-two', 'thread-two')
        packets = [({'method': 'item/agentMessage/delta', 'params': {'threadId': 'thread-one', 'delta': 'test-only'}}, ['desktop', 'phone-one']),
                   ({'method': 'thread/started', 'params': {'thread': {'id': 'thread-two'}}}, ['desktop', 'phone-two']),
                   ({'method': 'turn/completed', 'params': {'threadId': 'thread-other'}}, ['desktop']),
                   ({'method': 'account/updated', 'params': {}}, ['desktop'])]
        for packet, targets in packets:
            self.assertEqual([action.target for action in self.router.backend(packet)], targets)

    def test_server_approvals_and_tools_only_reach_desktop_and_restore_server_id(self):
        self.initialize()
        self.subscribe('phone-one')
        for method in ('item/commandExecution/requestApproval', 'item/fileChange/requestApproval',
                       'item/permissions/requestApproval', 'item/tool/requestUserInput', 'item/tool/call'):
            server = {'id': 99, 'method': method, 'params': {'threadId': 'thread-one', 'test': True}}
            actions = self.router.backend(server)
            self.assertEqual(len(actions), 1)
            self.assertEqual(actions[0].target, 'desktop')
            response = {'id': actions[0].packet['id'], 'result': {'decision': 'decline'}}
            self.assertEqual(self.router.receive('phone-one', response), [proxy.Action('close', 'phone-one')])
            self.assertEqual(self.router.receive('desktop', response), [proxy.Action('backend', {'id': 99, 'result': {'decision': 'decline'}})])
        self.assertEqual(self.router.receive('desktop', {'id': 'unknown', 'result': {}}), [])

    def test_desktop_subscriptions_are_retained_until_last_client_unsubscribes(self):
        self.initialize()
        self.subscribe('desktop')
        self.subscribe('phone-one')
        first = self.router.receive('phone-one', {'id': 3, 'method': 'thread/unsubscribe', 'params': {'threadId': 'thread-one'}})
        self.assertEqual(first, [proxy.Action('phone-one', {'id': 3, 'result': {'status': 'unsubscribed'}})])
        self.assertEqual(self.router.clients['desktop'], {'thread-one'})
        self.assertEqual(self.router.clients['phone-one'], set())
        last = self.request('desktop', 3, 'thread/unsubscribe', {'threadId': 'thread-one'})
        response = self.router.backend({'id': last.packet['id'], 'result': {'status': 'unsubscribed'}})
        self.assertEqual(response[0].packet['id'], 3)
        self.assertEqual(self.router.clients['desktop'], set())

    def test_pending_desktop_resume_prevents_bridge_unsubscribe_unloading_thread(self):
        self.initialize()
        self.subscribe('phone-one')
        desktop = self.request('desktop', 4, 'thread/resume', {'threadId': 'thread-one'})
        actions = self.router.receive('phone-one', {'id': 4, 'method': 'thread/unsubscribe', 'params': {'threadId': 'thread-one'}})
        self.assertEqual([action.target for action in actions], ['phone-one'])
        self.router.backend({'id': desktop.packet['id'], 'result': {'thread': {'id': 'thread-one'}}})
        self.assertIn('thread-one', self.router.clients['desktop'])

    def test_failed_last_pending_resume_cleans_up_previously_retained_subscription(self):
        self.initialize()
        self.subscribe('phone-one')
        desktop = self.request('desktop', 4, 'thread/resume', {'threadId': 'thread-one'})
        self.router.receive('phone-one', {'id': 4, 'method': 'thread/unsubscribe', 'params': {'threadId': 'thread-one'}})
        actions = self.router.backend({'id': desktop.packet['id'], 'error': {'code': -32603, 'message': 'test-only failure'}})
        cleanup = next(action for action in actions if action.target == 'backend')
        self.assertEqual(cleanup.packet['method'], 'thread/unsubscribe')
        self.assertEqual(cleanup.packet['params'], {'threadId': 'thread-one'})

    def test_last_unsubscribe_barrier_delays_later_desktop_resume_until_acknowledgement(self):
        self.initialize()
        self.subscribe('phone-one')
        unsubscribe = self.request('phone-one', 3, 'thread/unsubscribe', {'threadId': 'thread-one'})
        self.assertEqual(self.router.receive('desktop', {'id': 3, 'method': 'thread/resume', 'params': {'threadId': 'thread-one'}}), [])
        self.assertEqual(len(self.router.deferred), 1)
        actions = self.router.backend({'id': unsubscribe.packet['id'], 'result': {'status': 'unsubscribed'}})
        resume = next(action for action in actions if action.target == 'backend')
        self.assertEqual(resume.packet['method'], 'thread/resume')
        self.assertEqual(self.router.deferred, [])
        self.assertEqual(self.router.deferred_bytes, 0)
        response = self.router.backend({'id': resume.packet['id'], 'result': {'thread': {'id': 'thread-one'}}})
        self.assertEqual(response[0].packet['id'], 3)
        self.assertEqual(self.router.clients['desktop'], {'thread-one'})

    def test_disconnect_cleanup_barrier_also_delays_later_resume(self):
        self.initialize()
        self.subscribe('phone-one')
        cleanup = self.router.disconnect('phone-one')[0]
        self.assertEqual(self.router.receive('desktop', {'id': 3, 'method': 'thread/resume', 'params': {'threadId': 'thread-one'}}), [])
        actions = self.router.backend({'id': cleanup.packet['id'], 'result': {'status': 'unsubscribed'}})
        self.assertEqual(len(actions), 1)
        self.assertEqual(actions[0].packet['method'], 'thread/resume')

    def test_queued_turn_start_keeps_all_input_and_message_identity_fields(self):
        self.initialize()
        self.subscribe('phone-one')
        unsubscribe = self.request('phone-one', 3, 'thread/unsubscribe', {'threadId': 'thread-one'})
        packet = {'id': 3, 'method': 'turn/start', 'params': {'threadId': 'thread-one', 'clientUserMessageId': 'test-only-id',
                  'input': [{'type': 'text', 'text': 'test-only prompt'}], 'sandboxPolicy': {'type': 'readOnly', 'networkAccess': False}}}
        before = copy.deepcopy(packet)
        self.assertEqual(self.router.receive('desktop', packet), [])
        packet['params']['input'][0]['text'] = 'changed-by-test-caller'
        actions = self.router.backend({'id': unsubscribe.packet['id'], 'result': {'status': 'unsubscribed'}})
        start = next(action for action in actions if action.target == 'backend')
        self.assertEqual(start.packet, {**before, 'id': start.packet['id']})

    def test_long_desktop_deferred_turn_keeps_fields_and_single_frame_budget(self):
        self.initialize()
        self.subscribe('phone-one')
        unsubscribe = self.request('phone-one', 3, 'thread/unsubscribe', {'threadId': 'thread-one'})
        packet = {'jsonrpc': '2.0', 'id': 3, 'method': 'turn/start', 'params': {
                  'threadId': 'thread-one', 'clientUserMessageId': 'test-only-id',
                  'input': [{'type': 'text', 'text': 'x' * 1024}],
                  'sandboxPolicy': {'type': 'readOnly', 'networkAccess': False}}}
        before = copy.deepcopy(packet)
        with patch.object(proxy, 'MAX_FRAME_BYTES', 512), patch.object(proxy, 'MAX_QUEUE_BYTES', 768):
            self.assertEqual(self.router.receive('desktop', packet), [])
            self.assertGreater(self.router.deferred_bytes, 768)
            busy = self.router.receive('desktop', {'id': 4, 'method': 'thread/resume', 'params': {'threadId': 'thread-one'}})
            self.assertEqual(busy[0].packet['error']['code'], -32600)
            self.assertNotIn(proxy.request_key(4), self.router.live_ids['desktop'])
            actions = self.router.backend({'id': unsubscribe.packet['id'], 'result': {'status': 'unsubscribed'}})
        start = next(action for action in actions if action.target == 'backend')
        self.assertEqual(start.packet, {**before, 'id': start.packet['id']})
        self.assertEqual(self.router.deferred, [])
        self.assertEqual(self.router.deferred_bytes, 0)

    def test_disconnected_client_deferred_request_is_dropped_and_memory_released(self):
        self.initialize()
        self.subscribe('phone-one')
        unsubscribe = self.request('phone-one', 3, 'thread/unsubscribe', {'threadId': 'thread-one'})
        self.assertEqual(self.router.receive('phone-two', {'id': 3, 'method': 'thread/resume', 'params': {'threadId': 'thread-one'}}), [])
        self.assertGreater(self.router.deferred_bytes, 0)
        self.assertEqual(self.router.disconnect('phone-two'), [])
        self.assertEqual(self.router.deferred, [])
        self.assertEqual(self.router.deferred_bytes, 0)
        actions = self.router.backend({'id': unsubscribe.packet['id'], 'result': {'status': 'unsubscribed'}})
        self.assertEqual([action.target for action in actions], ['phone-one'])

    def test_deferred_transition_queue_is_bounded_and_busy_ids_are_released(self):
        self.initialize()
        self.subscribe('phone-one')
        self.request('phone-one', 3, 'thread/unsubscribe', {'threadId': 'thread-one'})
        with patch.object(proxy, 'MAX_QUEUE_BYTES', 16):
            actions = self.router.receive('phone-two', {'id': 3, 'method': 'thread/resume', 'params': {'threadId': 'thread-one'}})
        self.assertEqual(actions[0].target, 'phone-two')
        self.assertEqual(actions[0].packet['error']['code'], -32600)
        self.assertNotIn(proxy.request_key(3), self.router.live_ids['phone-two'])
        self.assertEqual(self.router.deferred_bytes, 0)

    def test_pending_desktop_turn_start_protects_thread_and_success_tracks_desktop(self):
        self.initialize()
        self.subscribe('phone-one')
        desktop = self.request('desktop', 4, 'turn/start', {'threadId': 'thread-one', 'input': []})
        actions = self.router.receive('phone-one', {'id': 4, 'method': 'thread/unsubscribe', 'params': {'threadId': 'thread-one'}})
        self.assertEqual([action.target for action in actions], ['phone-one'])
        self.router.backend({'id': desktop.packet['id'], 'result': {'turn': {'id': 'test-only'}}})
        self.assertIn('thread-one', self.router.clients['desktop'])

    def test_failed_unsubscribe_restores_client_reference(self):
        self.initialize()
        self.subscribe('phone-one')
        request = self.request('phone-one', 3, 'thread/unsubscribe', {'threadId': 'thread-one'})
        self.router.backend({'id': request.packet['id'], 'error': {'code': -32603, 'message': 'test-only failure'}})
        self.assertEqual(self.router.clients['phone-one'], {'thread-one'})

    def test_disconnect_does_not_unsubscribe_desktop_but_last_client_disconnect_does(self):
        self.initialize()
        self.subscribe('desktop')
        self.subscribe('phone-one')
        self.subscribe('phone-two', 'thread-two')
        self.assertEqual(self.router.disconnect('phone-one'), [])
        actions = self.router.disconnect('phone-two')
        self.assertEqual(len(actions), 1)
        self.assertEqual(actions[0].packet['params'], {'threadId': 'thread-two'})
        self.assertEqual(self.router.clients['desktop'], {'thread-one'})
        self.assertEqual(self.router.disconnect('phone-two'), [])

    def test_late_resume_after_disconnect_is_unsubscribed_without_replying_to_closed_client(self):
        self.initialize()
        request = self.request('phone-one', 3, 'thread/resume', {'threadId': 'thread-one'})
        self.assertEqual(self.router.disconnect('phone-one'), [])
        actions = self.router.backend({'id': request.packet['id'], 'result': {'thread': {'id': 'thread-one'}}})
        self.assertEqual(len(actions), 1)
        self.assertEqual(actions[0].target, 'backend')
        self.assertEqual(actions[0].packet['method'], 'thread/unsubscribe')
        self.router.backend({'id': actions[0].packet['id'], 'result': {'status': 'unsubscribed'}})
        self.assertEqual(self.router.cleanup_pending, set())

    def test_disconnect_cleanup_is_not_duplicated_by_late_resume(self):
        self.initialize()
        self.subscribe('phone-one')
        request = self.request('phone-one', 3, 'thread/resume', {'threadId': 'thread-one'})
        cleanup = self.router.disconnect('phone-one')
        self.assertEqual(len(cleanup), 1)
        self.assertEqual(self.router.backend({'id': request.packet['id'], 'result': {'thread': {'id': 'thread-one'}}}), [])

    def test_bridge_mutation_requires_subscription_and_dangerous_methods_are_rejected(self):
        self.initialize()
        for index, method in enumerate(('account/login/start', 'thread/archive', 'command/exec', 'thread/start',
                                        'item/permissions/requestApproval', 'turns/list'), start=2):
            actions = self.router.receive('phone-one', {'id': index, 'method': method, 'params': {}})
            self.assertEqual(actions[0].target, 'phone-one')
            self.assertEqual(actions[0].packet['error']['code'], -32601)
        for identity, method in ((20, 'turn/start'), (21, 'turn/interrupt')):
            actions = self.router.receive('phone-one', {'id': identity, 'method': method, 'params': {'threadId': 'desktop-other-thread'}})
            self.assertEqual(actions[0].packet['error']['code'], -32600)
        self.assertEqual(self.router.receive('phone-one', {'method': 'thread/archive', 'params': {}}), [proxy.Action('close', 'phone-one')])

    def test_bridge_requests_require_successful_initialize(self):
        actions = self.router.receive('phone-one', {'id': 1, 'method': 'thread/list', 'params': {}})
        self.assertEqual(actions[0].packet['error']['code'], -32600)

    def test_desktop_eof_clears_all_pending_clients_and_routes_nothing_further(self):
        self.initialize()
        pending = self.request('phone-one', 3, 'thread/read', {'threadId': 'thread-one'})
        self.assertEqual(self.router.disconnect('desktop'), [proxy.Action('stop', None)])
        self.assertEqual(self.router.clients, {})
        self.assertEqual(self.router.pending, {})
        self.assertEqual(self.router.backend({'id': pending.packet['id'], 'result': {}}), [])


class BlockingInput:
    def __init__(self):
        self.finished = threading.Event()
    def readline(self, _=-1):
        self.finished.wait(2)
        return b''
    def close(self):
        self.finished.set()


class ScriptedInput:
    """ScriptedInput 提供完整假 stdio 帧，读完后等测试关闭，避免 EOF 掩盖路由结果。"""
    def __init__(self, value, gate=None):
        self.stream = io.BytesIO(value)
        self.gate = gate
        self.finished = threading.Event()
        self.waiting = threading.Event()
        self.sizes = []
    def readline(self, size=-1):
        if self.gate is not None and not self.gate.wait(5):
            raise OSError('test-only backend request was not written')
        self.sizes.append(size)
        line = self.stream.readline(size)
        if line:
            return line
        self.waiting.set()
        self.finished.wait()
        return b''
    def close(self):
        self.finished.set()


class CapturingOutput(io.BytesIO):
    def __init__(self):
        super().__init__()
        self.written = threading.Event()
    def flush(self):
        super().flush()
        self.written.set()


class CountingOutput(CapturingOutput):
    def __init__(self, expected):
        super().__init__()
        self.expected = expected
        self.flushes = 0
        self.complete = threading.Event()
    def flush(self):
        super().flush()
        self.flushes += 1
        if self.flushes == self.expected:
            self.complete.set()


class FakeProcess:
    def __init__(self):
        self.stdin = io.BytesIO()
        self.stdout = BlockingInput()
        self.returncode = None
        self.terminations = 0
        self.kills = 0
        self._handle = 123
    def poll(self):
        return self.returncode
    def terminate(self):
        self.terminations += 1
        self.returncode = 0
        self.stdout.close()
    def kill(self):
        self.kills += 1
        self.returncode = 0
        self.stdout.close()
    def wait(self, timeout=None):
        if self.returncode is None:
            raise subprocess.TimeoutExpired('test-only process', timeout)
        return self.returncode


class FakeListener:
    def __init__(self):
        self.closed = threading.Event()
    def accept(self):
        self.closed.wait(2)
        raise OSError('test-only listener closed')
    def close(self):
        self.closed.set()


class BlockingPipe:
    def __init__(self):
        self.writing = threading.Event()
        self.closed = threading.Event()
    def send_bytes(self, _):
        self.writing.set()
        self.closed.wait(2)
        raise OSError('test-only pipe closed')
    def close(self):
        self.closed.set()


class ReceivingPipe(BlockingPipe):
    def __init__(self, frame):
        super().__init__()
        self.frame = frame
        self.limits = []
    def recv_bytes(self, maxlength):
        self.limits.append(maxlength)
        if len(self.frame) > maxlength:
            raise OSError('test-only oversized pipe frame')
        return self.frame


class BrokerTests(unittest.TestCase):
    def temporary(self):
        return tempfile.TemporaryDirectory(prefix='.stdio-proxy-test-', dir=Path(__file__).parent)

    def fake_platform(self, name):
        # 只替换代理的平台视图，保留真实文件操作，避免全局 os.name 影响 pathlib。
        return patch.object(proxy, 'os', SimpleNamespace(**{**vars(os), 'name': name}))

    def test_wire_size_json_validation_and_no_pickle_frames(self):
        self.assertEqual(proxy.decode_frame(proxy.encode_frame({'id': 1, 'result': {'text': '中文'}})), {'id': 1, 'result': {'text': '中文'}})
        for raw in (b'[]', b'{"x":NaN}', b'not-json', b'', b'\x80\x04pickle'):
            with self.assertRaises(proxy.ProxyError):
                proxy.decode_frame(raw)
        with patch.object(proxy, 'MAX_FRAME_BYTES', 32):
            with self.assertRaises(proxy.ProxyError):
                proxy.encode_frame({'x': 'x' * 32})
            with self.assertRaises(proxy.ProxyError):
                proxy.decode_frame(b'x' * 33)

    def bridge_broker(self, folder, client='bad-phone'):
        broker = proxy.Broker('test-only.exe', ['app-server'], 999, folder, stdin=io.BytesIO(), stdout=io.BytesIO())
        broker.router.connect(client)
        init = broker.router.receive('desktop', {'id': 1, 'method': 'initialize'})[0]
        broker.router.backend({'id': init.packet['id'], 'result': {}})
        broker.router.receive(client, {'id': 1, 'method': 'initialize'})
        broker.outputs[client] = proxy.FrameQueue()
        broker.connections[client] = BlockingPipe()
        return broker

    def start_stdio_reader(self, broker, source, raw):
        stream = ScriptedInput(raw)
        reader = threading.Thread(target=broker._read_stdio, args=(source, stream), daemon=True)
        self.addCleanup(reader.join, 2)
        self.addCleanup(stream.close)
        self.addCleanup(broker.shutdown)
        reader.start()
        self.assertTrue(stream.waiting.wait(2))
        return stream

    def test_fake_desktop_receives_complete_backend_replies_above_bridge_and_queue_limits(self):
        for payload_size in (proxy.MAX_FRAME_BYTES + 64, proxy.MAX_QUEUE_BYTES + 64):
            with self.subTest(payload_size=payload_size), self.temporary() as folder:
                desktop_request = {'jsonrpc': '2.0', 'id': 71, 'method': 'thread/read',
                                   'params': {'threadId': 'test-only-thread', 'includeTurns': True},
                                   'testExtension': {'values': [False, None, '中文'], 'largeText': 'y' * payload_size}}
                reply = {'jsonrpc': '2.0', 'id': 'yia-proxy:request:1', 'result': {
                         'thread': {'id': 'test-only-thread', 'turns': [{'text': 'x' * payload_size}]},
                         'metadata': {'testOnly': True, 'message': '完整字段\n中文'}}, 'testExtension': [0, 'kept']}
                raw_reply = json.dumps(reply, ensure_ascii=False).encode('utf-8') + b'\n'
                self.assertGreater(len(raw_reply), payload_size)
                desktop_input = ScriptedInput(json.dumps(desktop_request, ensure_ascii=False).encode('utf-8') + b'\n')
                desktop_output = CapturingOutput()
                process, listener = FakeProcess(), FakeListener()
                process.stdin = CapturingOutput()
                process.stdout = ScriptedInput(raw_reply, gate=process.stdin.written)
                broker = proxy.Broker('test-only-codex.exe', ['app-server'], 999, folder,
                                     stdin=desktop_input, stdout=desktop_output)
                results = []
                with self.fake_platform('nt'), patch.object(proxy.subprocess, 'Popen', return_value=process) as spawn, \
                     patch.object(proxy, 'WindowsJob'), patch.object(proxy, 'WindowsAppWatch'), \
                     patch.object(proxy, 'create_local_listener', return_value=listener), \
                     patch.object(proxy, 'protect', return_value=b'test-only-protected'):
                    worker = threading.Thread(target=lambda: results.append(broker.run()), daemon=True)
                    worker.start()
                    try:
                        self.assertTrue(desktop_output.written.wait(5))
                        self.assertTrue(process.stdout.waiting.wait(2))
                        self.assertFalse(broker.stop.is_set())
                        self.assertEqual(process.terminations, 0)
                        actual = proxy.decode_frame(desktop_output.getvalue().rstrip(b'\n'), trusted=True)
                        self.assertEqual(actual, {**reply, 'id': desktop_request['id']})
                        self.assertIs(type(actual['id']), int)
                        forwarded = proxy.decode_frame(process.stdin.getvalue().rstrip(b'\n'), trusted=True)
                        self.assertEqual(forwarded, {**desktop_request, 'id': reply['id']})
                        self.assertEqual(process.stdout.sizes, [-1, -1])
                    finally:
                        desktop_input.close()
                        worker.join(3)
                        if worker.is_alive():
                            broker.shutdown()
                            process.stdout.close()
                            worker.join(3)
                self.assertFalse(worker.is_alive())
                self.assertEqual(results, [0])
                self.assertEqual(process.terminations, 1)
                self.assertEqual(spawn.call_args.args[0], ['test-only-codex.exe', 'app-server'])

    def test_complete_oversized_backend_reply_closes_only_bridge_then_routes_desktop_event(self):
        with self.temporary() as folder:
            broker = self.bridge_broker(folder)
            broker.process = FakeProcess()
            pipe = broker.connections['bad-phone']
            request = broker.router.receive('bad-phone', {'id': 9, 'method': 'thread/read', 'params': {'threadId': 'test-only'}})[0]
            reply = {'id': request.packet['id'], 'result': {'text': 'x' * (proxy.MAX_FRAME_BYTES + 64)}}
            desktop = {'method': 'test-only-desktop-event', 'params': {'value': 'kept'}}
            raw = json.dumps(reply).encode('utf-8') + b'\n' + json.dumps(desktop).encode('utf-8') + b'\n'
            stream = self.start_stdio_reader(broker, 'backend', raw)
            self.assertEqual(stream.sizes, [-1, -1, -1])
            broker._handle_frame(*broker.incoming['backend'].get(block=False))
            self.assertTrue(pipe.closed.is_set())
            self.assertNotIn('bad-phone', broker.router.clients)
            self.assertFalse(broker.stop.is_set())
            self.assertEqual(broker.process.terminations, 0)
            broker._handle_frame(*broker.incoming['backend'].get(block=False))
            self.assertEqual(proxy.decode_frame(broker.outputs['desktop'].get(block=False)), desktop)
            broker._handle_frame('desktop', proxy.encode_frame({'id': 9, 'method': 'thread/read', 'params': {'threadId': 'test-only'}}))
            forwarded = proxy.decode_frame(broker.outputs['backend'].get(block=False))
            self.assertEqual(forwarded['method'], 'thread/read')
            self.assertIsNone(broker.outputs['backend'].get(block=False))
            self.assertFalse(broker.stop.is_set())

    def test_invalid_or_oversized_bridge_request_leaves_desktop_usable(self):
        frames = (b'{"id":1,"method":"thread/read","params":{"text":"' + b'x' * proxy.MAX_FRAME_BYTES + b'"}}',
                  b'{"id":1,"method":"thread/read","params":"\xff"}', b'{"id":{},"method":"thread/read"}')
        for frame in frames:
            with self.subTest(size=len(frame)), self.temporary() as folder:
                broker = self.bridge_broker(folder)
                pipe = broker.connections['bad-phone']
                broker._handle_frame('bad-phone', frame)
                self.assertTrue(pipe.closed.is_set())
                self.assertNotIn('bad-phone', broker.router.clients)
                self.assertFalse(broker.stop.is_set())
                broker._handle_frame('desktop', proxy.encode_frame({'id': 2, 'method': 'thread/read', 'params': {'threadId': 'test-only'}}))
                self.assertEqual(proxy.decode_frame(broker.outputs['backend'].get(block=False))['method'], 'thread/read')
                broker.shutdown()

    def test_bridge_reader_size_or_input_queue_failure_closes_only_that_client(self):
        request = proxy.encode_frame({'id': 2, 'method': 'thread/read', 'params': {'threadId': 'test-only'}})
        for frame in (b'x' * (proxy.MAX_FRAME_BYTES + 1), request):
            with self.subTest(size=len(frame)), self.temporary() as folder:
                broker = self.bridge_broker(folder)
                broker.process = FakeProcess()
                broker.router.connect('other-phone')
                pipe = ReceivingPipe(frame)
                broker.connections['bad-phone'] = pipe
                broker.incoming['bridge'] = proxy.FrameQueue(max_items=1)
                self.assertTrue(broker.incoming['bridge'].put(('other-phone', request), len(request)))
                self.assertTrue(broker.slots.acquire(blocking=False))
                with patch.object(proxy.connection, 'deliver_challenge'), patch.object(proxy.connection, 'answer_challenge'):
                    broker._serve('bad-phone', pipe)
                self.assertTrue(pipe.closed.is_set())
                self.assertEqual(pipe.limits, [proxy.MAX_FRAME_BYTES])
                self.assertEqual(broker.controls.get_nowait()[0], 'connect')
                kind, client, _ = broker.controls.get_nowait()
                self.assertEqual(kind, 'disconnect')
                broker._dispatch(broker._disconnect(client))
                self.assertNotIn('bad-phone', broker.router.clients)
                self.assertIn('other-phone', broker.router.clients)
                self.assertFalse(broker.stop.is_set())
                self.assertEqual(broker.process.terminations, 0)
                self.assertEqual(broker.incoming['bridge'].get(block=False), ('other-phone', request))
                self.assertTrue(broker._post('desktop', request))
                broker._handle_frame(*broker.incoming['desktop'].get(block=False))
                self.assertEqual(proxy.decode_frame(broker.outputs['backend'].get(block=False))['method'], 'thread/read')
                broker.shutdown()

    def test_near_limit_bridge_error_response_closes_only_bridge(self):
        with self.temporary() as folder:
            broker = self.bridge_broker(folder)
            pipe = broker.connections['bad-phone']
            packet = {'id': '', 'method': 'test-only-forbidden'}
            packet['id'] = 'x' * (512 - len(proxy.encode_frame(packet)))
            frame = proxy.encode_frame(packet)
            self.assertEqual(len(frame), 512)
            with patch.object(proxy, 'MAX_FRAME_BYTES', 512):
                broker._handle_frame('bad-phone', frame)
            self.assertTrue(pipe.closed.is_set())
            self.assertFalse(broker.stop.is_set())
            self.assertIsNone(broker.outputs['backend'].get(block=False))
            broker._handle_frame('desktop', proxy.encode_frame({'id': 2, 'method': 'thread/read'}))
            self.assertIsNotNone(broker.outputs['backend'].get(block=False))
            broker.shutdown()

    def test_deferred_bridge_decode_failure_drops_other_unsent_bridge_frames_and_keeps_desktop(self):
        with self.temporary() as folder:
            broker = self.bridge_broker(folder)
            resume = broker.router.receive('bad-phone', {'id': 2, 'method': 'thread/resume', 'params': {'threadId': 'thread-test'}})[0]
            broker.router.backend({'id': resume.packet['id'], 'result': {'thread': {'id': 'thread-test'}}})
            unsubscribe = broker.router.receive('bad-phone', {'id': 3, 'method': 'thread/unsubscribe', 'params': {'threadId': 'thread-test'}})[0]
            for identity in (4, 5):
                self.assertEqual(broker.router.receive('bad-phone', {'id': identity, 'method': 'thread/resume', 'params': {'threadId': 'thread-test'}}), [])
            desktop = {'id': 2, 'method': 'turn/start', 'params': {'threadId': 'thread-test',
                       'clientUserMessageId': 'test-only-desktop-id', 'input': [{'type': 'text', 'text': 'kept'}]}}
            self.assertEqual(broker.router.receive('desktop', desktop), [])
            failed_frame = broker.router.deferred[0][2]
            original_decode = proxy.decode_frame
            def decode(value, *, trusted=False):
                if value == failed_frame and not trusted:
                    raise proxy.ProxyError('Invalid RPC frame')
                return original_decode(value, trusted=trusted)
            acknowledgement = proxy.encode_frame({'id': unsubscribe.packet['id'], 'result': {'status': 'unsubscribed'}})
            with patch.object(proxy, 'decode_frame', side_effect=decode):
                broker._handle_frame('backend', acknowledgement)
            self.assertNotIn('bad-phone', broker.router.clients)
            self.assertEqual(broker.router.deferred, [])
            self.assertEqual(broker.router.deferred_bytes, 0)
            self.assertFalse(broker.stop.is_set())
            forwarded = proxy.decode_frame(broker.outputs['backend'].get(block=False))
            self.assertEqual(forwarded, {**desktop, 'id': forwarded['id']})
            self.assertIsNone(broker.outputs['backend'].get(block=False))
            self.assertEqual({pending.client for pending in broker.router.pending.values()}, {'desktop'})
            broker.shutdown()

    def test_deep_json_bridge_frame_closes_only_bridge_and_desktop_stays_usable(self):
        nested = b'{"x":' * 1100 + b'0' + b'}' * 1100
        # CPython 各版本 C JSON 深度上限不同，以故障注入固定递归失败条件。
        with patch.object(proxy.json, 'loads', side_effect=RecursionError('test-only nesting')):
            with self.assertRaises(proxy.ProxyError):
                proxy.decode_frame(nested)
        with patch.object(proxy.json, 'dumps', side_effect=RecursionError('test-only nesting')):
            with self.assertRaises(proxy.ProxyError):
                proxy.encode_frame({'x': {}})
        with self.temporary() as folder:
            broker = self.bridge_broker(folder)
            pipe = broker.connections['bad-phone']
            with patch.object(proxy.json, 'loads', side_effect=RecursionError('test-only nesting')):
                broker._handle_frame('bad-phone', nested)
            self.assertTrue(pipe.closed.is_set())
            self.assertNotIn('bad-phone', broker.router.clients)
            self.assertFalse(broker.stop.is_set())
            broker._handle_frame('desktop', proxy.encode_frame({'id': 2, 'method': 'thread/read', 'params': {'threadId': 'test-only'}}))
            self.assertIsNotNone(broker.outputs['backend'].get(block=False))
            self.assertFalse(broker.stop.is_set())
            broker.shutdown()

    def test_restored_bridge_id_oversized_response_does_not_stop_desktop(self):
        with self.temporary() as folder:
            broker = self.bridge_broker(folder)
            pipe = broker.connections['bad-phone']
            identity = 'x' * 400
            request = broker.router.receive('bad-phone', {'id': identity, 'method': 'thread/read', 'params': {'threadId': 'test-only'}})[0]
            actions = broker.router.backend({'id': request.packet['id'], 'result': {'text': 'y' * 400}})
            desktop = {'method': 'test-only-desktop-event', 'params': {}}
            with patch.object(proxy, 'MAX_FRAME_BYTES', 512):
                broker._dispatch(actions + [proxy.Action('desktop', desktop)])
            self.assertTrue(pipe.closed.is_set())
            self.assertFalse(broker.stop.is_set())
            self.assertEqual(proxy.decode_frame(broker.outputs['desktop'].get(block=False)), desktop)
            broker.shutdown()

    def test_namespace_growth_near_wire_limit_abandons_only_unsent_bridge_request(self):
        with self.temporary() as folder:
            broker = self.bridge_broker(folder)
            pipe = broker.connections['bad-phone']
            packet = {'id': 2, 'method': 'thread/read', 'params': {'threadId': ''}}
            packet['params']['threadId'] = 'x' * (512 - len(proxy.encode_frame(packet)))
            frame = proxy.encode_frame(packet)
            self.assertEqual(len(frame), 512)
            with patch.object(proxy, 'MAX_FRAME_BYTES', 512):
                broker._handle_frame('bad-phone', frame)
            self.assertTrue(pipe.closed.is_set())
            self.assertFalse(broker.stop.is_set())
            self.assertEqual(broker.router.pending, {})
            self.assertIsNone(broker.outputs['backend'].get(block=False))
            broker.shutdown()

    def test_multiple_deferred_oversized_requests_do_not_restart_closed_bridge_or_stop_desktop(self):
        with self.temporary() as folder:
            broker = self.bridge_broker(folder)
            resume = broker.router.receive('bad-phone', {'id': 2, 'method': 'thread/resume', 'params': {'threadId': 'thread-test'}})[0]
            broker.router.backend({'id': resume.packet['id'], 'result': {'thread': {'id': 'thread-test'}}})
            unsubscribe = broker.router.receive('bad-phone', {'id': 3, 'method': 'thread/unsubscribe', 'params': {'threadId': 'thread-test'}})[0]
            with patch.object(proxy, 'MAX_FRAME_BYTES', 512):
                for identity in (4, 5):
                    packet = {'id': identity, 'method': 'thread/resume', 'params': {'threadId': 'thread-test', 'developerInstructions': ''}}
                    packet['params']['developerInstructions'] = 'x' * (512 - len(proxy.encode_frame(packet)))
                    self.assertEqual(broker.router.receive('bad-phone', packet), [])
                actions = broker.router.backend({'id': unsubscribe.packet['id'], 'result': {'status': 'unsubscribed'}})
                broker._dispatch(actions)
            self.assertNotIn('bad-phone', broker.router.clients)
            self.assertEqual(broker.router.pending, {})
            self.assertFalse(broker.stop.is_set())
            self.assertIsNone(broker.outputs['backend'].get(block=False))
            broker.shutdown()

    def test_full_unsubscribe_ack_queue_drops_deferred_near_limit_request_without_stopping_desktop(self):
        with self.temporary() as folder:
            broker = self.bridge_broker(folder)
            resume = broker.router.receive('bad-phone', {'id': 2, 'method': 'thread/resume', 'params': {'threadId': 'thread-test'}})[0]
            broker.router.backend({'id': resume.packet['id'], 'result': {'thread': {'id': 'thread-test'}}})
            unsubscribe = broker.router.receive('bad-phone', {'id': 3, 'method': 'thread/unsubscribe', 'params': {'threadId': 'thread-test'}})[0]
            broker.outputs['bad-phone'] = proxy.FrameQueue(max_items=1)
            broker.outputs['bad-phone'].put(b'full-test-only-queue', 20)
            with patch.object(proxy, 'MAX_FRAME_BYTES', 512):
                packet = {'id': 4, 'method': 'thread/resume', 'params': {'threadId': 'thread-test', 'developerInstructions': ''}}
                packet['params']['developerInstructions'] = 'x' * (512 - len(proxy.encode_frame(packet)))
                self.assertEqual(broker.router.receive('bad-phone', packet), [])
                actions = broker.router.backend({'id': unsubscribe.packet['id'], 'result': {'status': 'unsubscribed'}})
                broker._dispatch(actions)
            self.assertNotIn('bad-phone', broker.router.clients)
            self.assertEqual(broker.router.pending, {})
            self.assertFalse(broker.stop.is_set())
            self.assertIsNone(broker.outputs['backend'].get(block=False))
            broker.shutdown()

    def test_output_queue_is_bounded_by_items_and_bytes(self):
        output = proxy.FrameQueue(max_items=2, max_bytes=3)
        self.assertTrue(output.put(b'ab', 2))
        self.assertFalse(output.put(b'cd', 2))
        self.assertTrue(output.put(b'c', 1))
        self.assertFalse(output.put(b'', 0))
        self.assertEqual(output.get(block=False), b'ab')
        self.assertTrue(output.put(b'de', 2))
        output.close()
        self.assertIsNone(output.get())
        self.assertFalse(output.put(b'x', 1))

    def test_trusted_queue_accepts_only_one_oversized_frame_and_close_or_stop_wakes_waiter(self):
        output = proxy.FrameQueue(max_items=2, max_bytes=3, allow_oversized=True)
        self.assertTrue(output.put(b'abcd', 4))
        self.assertFalse(output.put(b'efgh', 4))
        self.assertFalse(output.put(b'', 0))
        self.assertEqual(output.get(block=False), b'abcd')
        self.assertTrue(output.put(b'a', 1))
        self.assertFalse(output.put(b'bcde', 4))
        self.assertEqual(output.get(block=False), b'a')
        output.close()
        for finish in ('close', 'stop'):
            with self.subTest(finish=finish):
                output = proxy.FrameQueue(max_items=1, max_bytes=3, allow_oversized=True)
                stop = threading.Event()
                done = threading.Event()
                results = []
                self.assertTrue(output.put(b'abcd', 4))
                def put():
                    results.append(output.put(b'efgh', 4, block=True, stop=stop))
                    done.set()
                worker = threading.Thread(target=put, daemon=True)
                worker.start()
                self.assertFalse(done.wait(0.05))
                if finish == 'close':
                    output.close()
                else:
                    stop.set()
                self.assertTrue(done.wait(1))
                worker.join(1)
                self.assertEqual(results, [False])
                output.close()

    def test_trusted_output_backpressure_caches_frame_and_shutdown_clears_pending_actions(self):
        with self.temporary() as folder:
            broker = self.bridge_broker(folder)
            output = proxy.FrameQueue(max_items=1, max_bytes=3, allow_oversized=True)
            broker.outputs['desktop'] = output
            desktop = {'jsonrpc': '2.0', 'method': 'test-only-event', 'params': {'kept': '中文'}}
            self.assertTrue(output.put(b'first', 5))
            with patch.object(proxy, 'encode_frame', wraps=proxy.encode_frame) as encode:
                broker._dispatch([proxy.Action('desktop', desktop)])
                self.assertFalse(broker.stop.is_set())
                self.assertEqual(broker.pending_output_counts['desktop'], 1)
                self.assertIs(broker.pending_outputs['desktop'][0].action.packet, desktop)
                broker._flush_outputs()
                broker._flush_outputs()
                self.assertEqual(encode.call_count, 1)
                self.assertEqual(output.get(block=False), b'first')
                broker._flush_outputs()
                self.assertEqual(encode.call_count, 1)
            self.assertEqual(proxy.decode_frame(output.get(block=False)), desktop)
            self.assertEqual(broker.pending_output_counts['desktop'], 0)
            self.assertTrue(output.put(b'first', 5))
            broker._dispatch([proxy.Action('desktop', desktop)])
            self.assertEqual(broker.pending_output_counts['desktop'], 1)
            broker.shutdown()
            self.assertEqual(broker.pending_output_counts['desktop'], 0)
            self.assertEqual(list(broker.pending_outputs['desktop']), [])
            self.assertEqual(broker.exit_code, 0)

    def test_closed_stdio_output_stops_without_retrying_forever(self):
        for target in ('desktop', 'backend'):
            with self.subTest(target=target), self.temporary() as folder:
                broker = self.bridge_broker(folder)
                broker.outputs[target].close()
                packet = {'method': 'test-only-event'} if target == 'desktop' else {'id': 2, 'method': 'thread/read'}
                if target == 'desktop':
                    broker._dispatch([proxy.Action(target, packet)])
                else:
                    broker._handle_frame('desktop', proxy.encode_frame(packet))
                self.assertTrue(broker.stop.is_set())
                self.assertEqual(broker.exit_code, 1)
                broker.shutdown()
                self.assertEqual(list(broker.pending_outputs[target]), [])

    def test_full_desktop_output_pauses_local_busy_replies_before_consuming_more_input(self):
        with self.temporary() as folder:
            broker = self.bridge_broker(folder)
            for identity in range(proxy.MAX_PENDING_DESKTOP):
                broker.router.receive('desktop', {'id': 1000 + identity, 'method': 'thread/read'})
            broker.outputs['desktop'] = proxy.FrameQueue(max_items=1)
            self.assertTrue(broker.outputs['desktop'].put(b'full', 4))
            for identity in (2000, 2001, 2002):
                self.assertTrue(broker._post('desktop', proxy.encode_frame({'id': identity, 'method': 'thread/read'})))
            queued = threading.Event()
            original_queue = broker._queue_action
            def queue_action(action):
                original_queue(action)
                queued.set()
            results = []
            with patch.object(broker, 'start'), patch.object(broker, '_queue_action', side_effect=queue_action):
                worker = threading.Thread(target=lambda: results.append(broker.run()), daemon=True)
                worker.start()
                try:
                    self.assertTrue(queued.wait(1))
                    self.assertFalse(broker.stop.is_set())
                    self.assertEqual(broker.pending_output_counts['desktop'], 1)
                    self.assertEqual(broker.pending_outputs['desktop'][0].action.packet['error']['code'], -32600)
                    self.assertEqual(len(broker.incoming['desktop'].items), 2)
                finally:
                    broker.stop.set()
                    broker.wake.set()
                    worker.join(3)
                    if worker.is_alive():
                        broker.shutdown()
                        worker.join(3)
            self.assertFalse(worker.is_alive())
            self.assertEqual(results, [0])

    def test_large_disconnect_cleanup_is_lazy_and_respects_total_pending_capacity(self):
        with self.temporary() as folder:
            broker = self.bridge_broker(folder)
            for index in range(proxy.MAX_BRIDGE_CLIENTS - 1):
                client = 'other-phone-' + str(index)
                broker.router.connect(client)
                broker.router.receive(client, {'id': 0, 'method': 'initialize'})
            for client in tuple(broker.router.clients):
                limit = proxy.MAX_PENDING_DESKTOP if client == 'desktop' else proxy.MAX_PENDING_BRIDGE
                for identity in range(limit):
                    broker.router.receive(client, {'id': 1000 + identity, 'method': 'thread/read'})
            self.assertEqual(len(broker.router.pending), proxy.MAX_PENDING_TOTAL)
            broker.router.clients['bad-phone'].update('test-only-' + str(index) for index in range(proxy.MAX_QUEUED_ACTIONS + 10))
            broker.outputs['backend'] = proxy.FrameQueue(max_items=1, allow_oversized=True)
            broker._dispatch(broker._disconnect('bad-phone'))
            self.assertEqual(len(broker.pending_outputs['backend']), 1)
            self.assertIsInstance(broker.pending_outputs['backend'][0], proxy.CleanupBatch)
            self.assertEqual(broker.cleanup_clients, {'bad-phone'})
            self.assertEqual(broker.pending_output_counts['backend'], 0)
            self.assertEqual(len(broker.router.pending), proxy.MAX_PENDING_TOTAL)
            self.assertIsNone(broker.outputs['backend'].get(block=False))
            identity = next(key for key, pending in broker.router.pending.items() if pending.client == 'desktop')
            broker._handle_frame('backend', proxy.encode_frame({'id': identity, 'result': {}}))
            broker._flush_outputs()
            cleanup = proxy.decode_frame(broker.outputs['backend'].get(block=False))
            self.assertEqual(cleanup['method'], 'thread/unsubscribe')
            self.assertEqual(len(broker.router.pending), proxy.MAX_PENDING_TOTAL)
            self.assertEqual(len(broker.pending_outputs['backend']), 1)
            self.assertFalse(broker.stop.is_set())
            broker.shutdown()

    def test_full_backend_queue_drops_unsent_bridge_turn_and_preserves_desktop_frame(self):
        with self.temporary() as folder:
            broker = self.bridge_broker(folder)
            for client in ('desktop', 'bad-phone'):
                resume = broker.router.receive(client, {'id': 2, 'method': 'thread/resume', 'params': {'threadId': 'thread-test'}})[0]
                broker.router.backend({'id': resume.packet['id'], 'result': {'thread': {'id': 'thread-test'}}})
            output = proxy.FrameQueue(max_items=1)
            broker.outputs['backend'] = output
            desktop = {'id': 'test-only-existing-desktop', 'method': 'turn/start', 'params': {'threadId': 'thread-test', 'input': []}}
            encoded_desktop = proxy.encode_frame(desktop)
            self.assertTrue(output.put(encoded_desktop, len(encoded_desktop)))
            phone = {'id': 3, 'method': 'turn/start', 'params': {'threadId': 'thread-test',
                     'clientUserMessageId': 'test-only-unsent', 'input': [{'type': 'text', 'text': 'test-only'}]}}
            broker._handle_frame('bad-phone', proxy.encode_frame(phone))
            self.assertNotIn('bad-phone', broker.router.clients)
            self.assertFalse(broker.stop.is_set())
            self.assertEqual(broker.router.pending, {})
            self.assertEqual(proxy.decode_frame(output.get(block=False)), desktop)
            self.assertIsNone(output.get(block=False))
            broker._handle_frame('desktop', proxy.encode_frame({'id': 3, 'method': 'thread/read', 'params': {'threadId': 'thread-test'}}))
            self.assertEqual(proxy.decode_frame(output.get(block=False))['method'], 'thread/read')
            self.assertIsNone(output.get(block=False))
            broker.shutdown()

    def test_bidirectional_backpressure_drains_backend_and_preserves_cross_source_fifo(self):
        with self.temporary() as folder:
            broker = self.bridge_broker(folder)
            broker.incoming['backend'] = proxy.FrameQueue(max_items=1)
            broker.outputs['backend'] = proxy.FrameQueue(max_items=1, allow_oversized=True)
            desktop_output = CountingOutput(expected=4)
            broker.stdout = desktop_output
            resume = broker.router.receive('bad-phone', {'id': 2, 'method': 'thread/resume', 'params': {'threadId': 'thread-test'}})[0]
            broker.router.backend({'id': resume.packet['id'], 'result': {'thread': {'id': 'thread-test'}}})
            unsubscribe = broker.router.receive('bad-phone', {'id': 3, 'method': 'thread/unsubscribe', 'params': {'threadId': 'thread-test'}})[0]
            later = {'id': 2, 'method': 'thread/resume', 'params': {'threadId': 'thread-test'}, 'testOrder': 4}
            self.assertEqual(broker.router.receive('desktop', later), [])
            acknowledgement = proxy.encode_frame({'id': unsubscribe.packet['id'], 'result': {'status': 'unsubscribed'}})
            self.assertTrue(broker._post('backend', acknowledgement))
            first = broker.router.receive('desktop', {'id': 10, 'method': 'thread/read', 'params': {'threadId': 'thread-test'}, 'testOrder': 1})[0]
            second = broker.router.receive('desktop', {'id': 11, 'method': 'thread/read', 'params': {'threadId': 'thread-test'}, 'testOrder': 2})[0]
            calls, results = [], []
            writing = threading.Event()
            class ReplyingInput:
                def write(self, raw):
                    packet = proxy.decode_frame(raw.rstrip(b'\n'), trusted=True)
                    calls.append(packet)
                    writing.set()
                    result = {'thread': {'id': 'thread-test'}} if packet['method'] == 'thread/resume' else {'testOrder': packet['testOrder']}
                    broker._post('backend', proxy.encode_frame({'id': packet['id'], 'result': result}))
                    return len(raw)
                def flush(self):
                    pass
            raw_first = proxy.encode_frame(first.packet)
            self.assertTrue(broker.outputs['backend'].put(raw_first, len(raw_first)))
            backend_writer = threading.Thread(target=broker._write_stdio, args=('backend', ReplyingInput()), daemon=True)
            desktop_writer = threading.Thread(target=broker._write_stdio, args=('desktop', desktop_output), daemon=True)
            backend_writer.start()
            self.assertTrue(writing.wait(1))
            raw_second = proxy.encode_frame(second.packet)
            self.assertTrue(broker.outputs['backend'].put(raw_second, len(raw_second)))
            earlier = {'id': 12, 'method': 'thread/read', 'params': {'threadId': 'thread-test'}, 'testOrder': 3}
            self.assertTrue(broker._post('desktop', proxy.encode_frame(earlier)))
            desktop_writer.start()
            with patch.object(broker, 'start'):
                worker = threading.Thread(target=lambda: results.append(broker.run()), daemon=True)
                worker.start()
                try:
                    self.assertTrue(desktop_output.complete.wait(3), 'The shared loop stopped draining backend replies')
                    self.assertFalse(broker.stop.is_set())
                    self.assertEqual([packet['testOrder'] for packet in calls], [1, 2, 3, 4])
                    self.assertEqual(len({packet['id'] for packet in calls}), 4)
                    replies = [proxy.decode_frame(line) for line in desktop_output.getvalue().splitlines()]
                    self.assertEqual([reply['id'] for reply in replies], [10, 11, 12, 2])
                    self.assertEqual(broker.router.pending, {})
                finally:
                    broker.stop.set()
                    broker.wake.set()
                    worker.join(3)
                    if worker.is_alive():
                        broker.shutdown()
                        worker.join(3)
                    backend_writer.join(2)
                    desktop_writer.join(2)
            self.assertFalse(worker.is_alive())
            self.assertFalse(backend_writer.is_alive())
            self.assertFalse(desktop_writer.is_alive())
            self.assertEqual(results, [0])

    def test_registry_encrypts_random_auth_and_cleans_only_owned_exact_files(self):
        with self.temporary() as folder, patch.object(proxy, 'protect', return_value=b'test-only-protected') as protect:
            registry = proxy.Registry(folder, 999)
            foreign = Path(folder) / 'broker-foreign.json'
            foreign.write_text('test-only', encoding='utf-8')
            registry.publish()
            metadata = json.loads(registry.path.read_text(encoding='utf-8'))
            self.assertEqual(set(metadata), {'version', 'pid', 'app_pid', 'pipe', 'protected_auth'})
            self.assertEqual(metadata['version'], 1)
            self.assertEqual(metadata['app_pid'], 999)
            self.assertTrue(metadata['pipe'].startswith(r'\\.\pipe\yia-codex-stdio-'))
            self.assertEqual(base64.b64decode(metadata['protected_auth']), b'test-only-protected')
            protect.assert_called_once_with(registry.authkey)
            self.assertEqual(len(registry.authkey), 32)
            self.assertNotIn(base64.b64encode(registry.authkey).decode('ascii'), json.dumps(metadata))
            registry.cleanup()
            self.assertFalse(registry.path.exists())
            self.assertTrue(foreign.exists())

    def test_desktop_eof_stops_fake_backend_and_closes_bridge_connections(self):
        with self.temporary() as folder:
            foreign = Path(folder) / 'broker-foreign.json'
            foreign.write_text('test-only', encoding='utf-8')
            process, listener = FakeProcess(), FakeListener()
            guard, watch = Mock(), Mock()
            broker = proxy.Broker('test-only-codex.exe', ['app-server', '--listen', 'stdio://'], 999, folder, stdin=io.BytesIO(), stdout=io.BytesIO())
            pipe = BlockingPipe()
            broker.connections['phone-test'] = pipe
            with self.fake_platform('nt'), patch.object(proxy.subprocess, 'Popen', return_value=process) as spawn, patch.object(proxy, 'WindowsJob', return_value=guard), \
                 patch.object(proxy, 'WindowsAppWatch', return_value=watch), patch.object(proxy, 'create_local_listener', return_value=listener), \
                 patch.object(proxy, 'protect', return_value=b'test-only-protected'):
                self.assertEqual(broker.run(), 0)
            self.assertEqual(spawn.call_args.args[0], ['test-only-codex.exe', 'app-server', '--listen', 'stdio://'])
            self.assertNotIn('env', spawn.call_args.kwargs)
            self.assertNotIn('cwd', spawn.call_args.kwargs)
            self.assertIsNone(spawn.call_args.kwargs['stderr'])
            self.assertEqual(process.terminations, 1)
            self.assertTrue(pipe.closed.is_set())
            self.assertTrue(listener.closed.is_set())
            guard.close.assert_called_once()
            watch.close.assert_called_once()
            self.assertFalse(broker.registry.path.exists())
            self.assertTrue(foreign.exists())
            self.assertFalse(broker.router.alive)

    def test_non_windows_broker_rejects_start_before_creating_native_resources(self):
        with self.temporary() as folder:
            broker = proxy.Broker('test-only-codex.exe', ['app-server'], 999, folder,
                                 stdin=io.BytesIO(), stdout=io.BytesIO())
            with self.fake_platform('posix'), patch.object(proxy.subprocess, 'Popen') as spawn, \
                 patch.object(proxy, 'WindowsJob') as guard, patch.object(proxy, 'WindowsAppWatch') as watch, \
                 patch.object(proxy, 'create_local_listener') as listen, patch.object(broker.registry, 'publish') as publish:
                with self.assertRaisesRegex(proxy.ProxyError, '^The desktop broker requires Windows$'):
                    broker.run()
            for resource in (spawn, guard, watch, listen, publish):
                resource.assert_not_called()
            self.assertTrue(broker.stop.is_set())
            self.assertFalse(broker.registry.path.exists())

    def test_slow_bridge_writer_is_disconnected_without_blocking_desktop_output(self):
        with self.temporary() as folder:
            broker = proxy.Broker('test-only.exe', ['app-server'], 999, folder, stdin=io.BytesIO(), stdout=io.BytesIO())
            broker.router.connect('slow-phone')
            pipe = BlockingPipe()
            output = proxy.FrameQueue(max_items=1, max_bytes=128)
            broker.connections['slow-phone'] = pipe
            broker.outputs['slow-phone'] = output
            self.assertTrue(output.put(b'first', 5))
            broker._thread(broker._write_pipe, 'slow-phone', pipe, output)
            self.assertTrue(pipe.writing.wait(0.5))
            self.assertTrue(output.put(b'second', 6))
            desktop = {'method': 'thread/test', 'params': {'threadId': 'test-only'}}
            broker._dispatch([proxy.Action('slow-phone', {'id': 1, 'result': {}}), proxy.Action('desktop', desktop)])
            self.assertTrue(pipe.closed.is_set())
            self.assertNotIn('slow-phone', broker.router.clients)
            self.assertFalse(broker.stop.is_set())
            self.assertEqual(proxy.decode_frame(broker.outputs['desktop'].get(block=False)), desktop)
            broker.shutdown()

    @unittest.skipUnless(os.name == 'nt', 'Windows pipe flags')
    def test_named_pipe_creation_rejects_remote_clients(self):
        import _winapi
        with patch.object(_winapi, 'CreateNamedPipe', return_value=123) as create, patch.object(_winapi, 'CloseHandle'):
            listener = proxy.create_local_listener(r'\\.\pipe\test-only-proxy')
            listener.close()
        self.assertTrue(create.call_args.args[2] & 0x8)
        self.assertIsNone(listener._authkey)

    def test_non_app_server_commands_keep_original_stdio_arguments(self):
        with self.temporary() as folder:
            executable = Path(folder) / 'test-only-codex.exe'
            executable.write_bytes(b'test-only placeholder; never executed')
            args = ['--real-codex', str(executable), '--desktop-app-pid', '999', '--registry-dir', folder,
                    '--', '--version', '-c', 'test.only="literal value"']
            with patch.object(proxy.subprocess, 'call', return_value=17) as call, patch.object(proxy.Broker, 'run') as run:
                self.assertEqual(proxy.main(args), 17)
            call.assert_called_once_with([str(executable), '--version', '-c', 'test.only="literal value"'])
            run.assert_not_called()
        self.assertTrue(proxy.uses_stdio_app_server(['app-server']))
        self.assertTrue(proxy.uses_stdio_app_server(['app-server', '--listen', 'stdio://']))
        for args in (['--version'], ['app-server', 'proxy', '--help'], ['app-server', 'generate-json-schema'],
                     ['app-server', '--listen=ws://127.0.0.1:1234'], ['app-server', '--help']):
            self.assertFalse(proxy.uses_stdio_app_server(args))

    def test_global_configured_stdio_enters_broker_with_original_arguments(self):
        commands = (
            ['-c', 'test.reasoning="medium"', 'app-server', '--analytics-default-enabled', '-c', 'test.sandbox="workspace-write"'],
            ['--config', 'test.value="literal value"', '--enable', 'test-feature', '--disable', 'other-feature', 'app-server', '--listen', 'stdio://'],
            ['--config=test.value="literal value"', '--enable=test-feature', '--disable=other-feature', '-ctest.command="app-server"', 'app-server', '--listen=stdio://'],
            ['-c', '--help', 'app-server', '--config', '--help'],
        )
        with self.temporary() as folder:
            executable = Path(folder) / 'test-only-codex.exe'
            executable.write_bytes(b'test-only placeholder; never executed')
            launcher = ['--real-codex', str(executable), '--desktop-app-pid', '999', '--registry-dir', folder, '--']
            for command in commands:
                with self.subTest(command=command):
                    original = list(command)
                    broker = Mock()
                    broker.run.return_value = 29
                    with patch.object(proxy, 'Broker', return_value=broker) as create, \
                         patch.object(proxy.subprocess, 'call', return_value=17) as call:
                        self.assertEqual(proxy.main(launcher + command), 29)
                    create.assert_called_once_with(str(executable), original, 999, folder)
                    broker.run.assert_called_once_with()
                    call.assert_not_called()
                    self.assertEqual(command, original)

    def test_non_stdio_global_commands_are_forwarded_unchanged(self):
        commands = (
            ['-c', 'test.prompt="app-server"', 'exec', 'app-server'],
            ['-c', 'app-server', 'exec', 'app-server'],
            ['--unknown-global', 'app-server'],
            ['--help', 'app-server'],
            ['-c', 'test.value=1', '--', 'app-server'],
            ['--config=test.value=1', 'app-server', '--help'],
            ['-c', 'test.value=1', 'app-server', '-c', 'test.other=2', 'generate-json-schema'],
            ['-c', 'test.value=1', 'app-server', 'proxy'],
            ['--enable', 'test-feature', 'app-server', '--listen=ws://127.0.0.1:1234'],
            ['-c', 'test.value=1', 'app-server', '--listen', 'ws://127.0.0.1:1234'],
            ['--disable=other-feature', 'app-server', '--listen'],
            ['--config', 'test.value=1', 'app-server', '--unknown-option', 'synthetic-value'],
            ['-c'],
            ['app-server', '--config'],
        )
        with self.temporary() as folder:
            executable = Path(folder) / 'test-only-codex.exe'
            executable.write_bytes(b'test-only placeholder; never executed')
            launcher = ['--real-codex', str(executable), '--desktop-app-pid', '999', '--registry-dir', folder, '--']
            for command in commands:
                with self.subTest(command=command):
                    original = list(command)
                    with patch.object(proxy, 'Broker') as create, patch.object(proxy.subprocess, 'call', return_value=17) as call:
                        self.assertEqual(proxy.main(launcher + command), 17)
                    call.assert_called_once_with([str(executable), *original])
                    create.assert_not_called()
                    self.assertEqual(command, original)

    def test_startup_failure_prints_only_static_diagnostic(self):
        with self.temporary() as folder:
            executable = Path(folder) / 'test-only-codex.exe'
            executable.write_bytes(b'test-only placeholder; never executed')
            args = ['--real-codex', str(executable), '--desktop-app-pid', '999', '--registry-dir', folder, '--', 'app-server']
            stderr, stdout = io.StringIO(), io.StringIO()
            # 注入标准流时提供 buffer，Broker 仍不会真正启动。
            stderr.buffer = io.BytesIO()
            stdout.buffer = io.BytesIO()
            with patch.object(proxy.Broker, 'run', side_effect=RuntimeError('private-test-only prompt')), \
                 patch.object(proxy.sys, 'stderr', stderr), patch.object(proxy.sys, 'stdout', stdout):
                self.assertEqual(proxy.main(args), 1)
            self.assertNotIn('private-test-only', stderr.getvalue())
            self.assertEqual(stdout.getvalue(), '')


class PayloadContractTests(unittest.TestCase):
    def test_prepared_payload_contains_all_runtime_imports_and_missing_module_fails(self):
        source = Path(__file__).resolve().parent
        def names(script):
            value = (source / script).read_text(encoding='utf-8-sig')
            assignment = re.search(r'^\$payloadNames = @\((.+)\)$', value, re.MULTILINE)
            self.assertIsNotNone(assignment)
            return [name for name in re.findall(r"'([^']+)'", assignment.group(1)) if name.endswith('.py')]
        prepared = names('prepare-desktop-proxy.ps1')
        self.assertEqual(prepared, names('install-desktop-proxy.ps1'))
        self.assertIn('stdio_proxy.py', prepared)
        with tempfile.TemporaryDirectory(prefix='stdio-payload-') as directory:
            root = Path(directory).resolve()
            for name in prepared:
                (root / name).write_bytes((source / name).read_bytes())
            code = ('import pathlib,sys; sys.path.insert(0,sys.argv[1]); import stdio_proxy; '
                    'root=pathlib.Path(sys.argv[1]).resolve(); '
                    'assert all(pathlib.Path(sys.modules[n].__file__).resolve().parent==root '
                    'for n in sys.argv[2:])')
            modules = [Path(name).stem for name in prepared]
            def run():
                return subprocess.run([sys.executable, '-I', '-B', '-c', code, str(root), *modules],
                                      cwd=root, stdout=subprocess.PIPE, stderr=subprocess.PIPE, timeout=10,
                                      creationflags=getattr(subprocess, 'CREATE_NO_WINDOW', 0))
            self.assertEqual(run().returncode, 0)
            for name in prepared:
                if name == 'stdio_proxy.py':
                    continue
                with self.subTest(missing=name):
                    path = root / name
                    payload = path.read_bytes()
                    path.unlink()
                    try:
                        self.assertNotEqual(run().returncode, 0)
                    finally:
                        path.write_bytes(payload)


if __name__ == '__main__':
    unittest.main()
