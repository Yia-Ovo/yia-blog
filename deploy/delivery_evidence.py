"""自动交付独有的公开目录快照、CI 和包内来源核对。"""
import os
from pathlib import Path
import tempfile

import deployment_cli as cli
import release_gate as gate

P = cli.PLAN
ROOT = Path(__file__).resolve().parents[1]
CDN = 'https://yia-static-pilot.pages.dev'


def exact_tree(root, files):
    """逐层拒绝额外目录和链接，不跟随目录联接，也不忽略枚举错误。"""
    children = {}
    for name in files:
        parent = Path()
        for part in Path(name).parts:
            children.setdefault(parent, set()).add(part)
            parent /= part
    for parent, expected in children.items():
        folder = P.local(root / parent, directory=True)
        with os.scandir(folder) as entries:
            actual = set()
            for entry in entries:
                P.need(entry.name in expected, 'UNEXPECTED_UPLOAD_MEMBER')
                actual.add(entry.name)
        P.need(actual == expected, 'UPLOAD_SET_MISMATCH')


def freeze_upload(candidate):
    inputs = gate.Inputs()
    manifest, manifest_sha = inputs.document(candidate / 'cdn-manifest.json')
    files = gate.manifest_files(manifest)
    proof_path = candidate / 'build-proof.json'
    proof, proof_sha = inputs.document(proof_path)
    build = candidate / 'frontend'
    P.need(proof['schema'] == 2 and Path(proof['source_root']) == ROOT
           and Path(proof['test_result_path']) == candidate / 'frontend-tests.json', 'WRONG_CANDIDATE')
    gate.build_evidence(inputs, proof_path, build, manifest_sha, CDN,
                        gate.sha(inputs.read(build / 'index.html')), gate.sha(inputs.read(build / 'favicon.svg')))
    source = candidate / 'cdn-upload'
    exact_tree(source, files)
    snapshot = Path(tempfile.mkdtemp(prefix='public-', dir=candidate.parent))
    for name, item in files.items():
        raw = inputs.read(source / name)
        P.need(len(raw) == item['bytes'] and gate.sha(raw) == item['sha256'], 'UPLOAD_BYTES_CHANGED')
        if item['kind'] == 'asset':
            P.need(raw == inputs.read(build / name), 'UPLOAD_BUILD_MISMATCH')
        target = snapshot / name
        target.parent.mkdir(parents=True, exist_ok=True)
        with target.open('xb') as out:
            out.write(raw)
    inputs.unchanged()
    exact_tree(source, files)
    verify_snapshot(snapshot, files)
    return snapshot, files, dict(frontend_build_proof_sha256=proof_sha, frontend_cdn_manifest_sha256=manifest_sha)


def verify_snapshot(snapshot, files):
    exact_tree(snapshot, files)
    for name, item in files.items():
        raw = P.read(snapshot / name, gate.MAX_FILE)
        P.need(len(raw) == item['bytes'] and P.sha(raw) == item['sha256'], 'UPLOAD_SNAPSHOT_CHANGED')


def bindings(folder):
    return {key: P.sha(P.read(folder / name, gate.MAX_REPORT)) for key, name in (
        ('frontend_build_proof_sha256', 'candidate/build-proof.json'),
        ('frontend_cdn_manifest_sha256', 'candidate/cdn-manifest.json'),
        ('frontend_cdn_acceptance_sha256', 'cdn-acceptance.json'))}


def verify_archive(folder, record):
    """相同提交的不同构建也必须匹配本次独占运行目录的全部证明。"""
    from delivery_watch import ci

    first = P.document(folder / 'ci.json')
    jobs = first['jobs']
    P.need(first['repo'].lower() == ci.REPOSITORY.lower() and first['workflow'] == ci.WORKFLOW
           and first['event'] == 'push' and first['branch'] == 'main'
           and sorted(j['name'] for j in jobs) == sorted(ci.CHECKS)
           and len({j['id'] for j in jobs}) == len(jobs)
           and all(type(j['id']) is int and j['id'] > 0 and j['app_id'] == ci.ACTIONS_APP
                   and j['status'] == 'completed' and j['conclusion'] == 'success'
                   and (j['head_sha'], j['run_id'], j['run_attempt']) ==
                   (first['head'], first['run'], first['attempt']) for j in jobs), 'ARCHIVE_CI_JOBS')
    P.need(first == P.document(folder / 'ci-before-upload.json')
           and (first['head'], first['repo'], first['run'], first['attempt']) ==
           (record['source']['head'], record['repo'], record['ci_run'], record['attempt'])
           and P.sha(P.read(folder / 'ci.json')) == record['ci_sha256'], 'ARCHIVE_CI_MISMATCH')
    current = bindings(folder)
    P.need(current == record['candidate'], 'CANDIDATE_CHANGED')
    archive = P.local(folder / 'releases' / record['archive'])
    release = archive.name.removesuffix('.tar.gz')
    expected = dict(current, base_commit=first['head'], source_status=[],
                    frontend_public_cdn_origin=record['origin'])
    expected['backend_build_proof_sha256'] = P.sha(P.read(
        folder / 'releases' / (release + '-backend') / 'backend-build-proof.json', 8 << 20))
    expected['frontend_gate_receipt_sha256'] = P.sha(P.read(
        folder / 'releases' / (release + '-entry') / 'entry-receipt.json', gate.MAX_REPORT))
    result = cli.REMOTE.archive_manifest(archive, release, expected_source=expected)
    P.need(cli.REMOTE.digest(archive) == record['sha256'], 'ARCHIVE_CHANGED')
    return result
