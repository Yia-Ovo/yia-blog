"""本模块附加到受审阅的远程脚本，使用同一份部署锁和备份校验。"""
import sys


def stream_archive(plan, plan_sha, job_id, resume):
    import select

    with locked():
        baseline(plan, 'deploy')
        checked_backup(plan, plan_sha)
        stage = regular(server_path(plan['stage_dir']), directory=True)
        archive = server_path('/root/' + plan['release_name'] + '.tar.gz')
        regular(archive, missing=True)
        require(not archive.exists(), 'UPLOAD_DESTINATION_EXISTS')
        partial = stage / (plan['tarball_sha256'] + '.partial')
        regular(partial, missing=not resume)
        if not resume:
            with partial.open('xb'):
                pass
            partial.chmod(0o600)
        size = partial.stat().st_size
        require(size <= plan['tarball_bytes'], 'PARTIAL_SIZE')
        require(shutil.disk_usage(stage).free >= plan['tarball_bytes'] - size + (256 << 20), 'UPLOAD_SPACE')
        print(json.dumps({'job_id': job_id, 'plan_sha256': plan_sha, 'offset': size,
                          'prefix': digest(partial), 'status': 'STREAM_READY'}), flush=True)
        # stdin 只承载确认信号。SFTP 通道关闭并确认所有写入后，才允许发布归档。
        require(select.select([sys.stdin.buffer], [], [], 600)[0], 'STREAM_TIMEOUT')
        require(sys.stdin.buffer.readline(16) == b'FINISH\n', 'STREAM_INTERRUPTED')
        baseline(plan, 'deploy')
        checked_backup(plan, plan_sha)
        regular(partial)
        require(partial.stat().st_size == plan['tarball_bytes'] and digest(partial) == plan['tarball_sha256'],
                'TARBALL_SHA_MISMATCH')
        with partial.open('r+b') as source:
            os.fsync(source.fileno())
        # link 在目标已存在时原子失败，避免覆盖历史包。
        os.link(partial, archive)
        partial.unlink()
        require(digest(archive) == plan['tarball_sha256'], 'TARBALL_SHA_MISMATCH')
    return {'status': 'TARBALL_VERIFIED'}
