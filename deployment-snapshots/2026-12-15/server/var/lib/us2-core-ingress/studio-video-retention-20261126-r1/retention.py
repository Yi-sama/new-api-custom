"""Preview or expire only final Studio video files on US2."""

import argparse
import json
import os
from pathlib import Path
import re
import socket
import stat
import time

VIDEO_ROOT = Path("/srv/us2-core-cutover-v1/config-parity-v1/sub-settings/runtime-v1/state/newapi/video-studio")
ENABLE_FILE = Path(__file__).resolve().with_name("enabled")
RETENTION_NS = 14 * 24 * 60 * 60 * 1_000_000_000
JOB_DIR = re.compile(r"studio_[0-9a-f]{32}")


def expire_videos(root, cutoff_ns, apply=False):
    if root != root.resolve(strict=True):
        raise RuntimeError("Video storage must be the configured absolute directory without symlinks")

    directory_flags = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW
    totals = {"video_files": 0, "eligible_files": 0, "eligible_bytes": 0, "deleted_files": 0}
    root_fd = os.open(root, directory_flags)
    try:
        device = os.fstat(root_fd).st_dev
        with os.scandir(root_fd) as entries:
            for job in entries:
                if not JOB_DIR.fullmatch(job.name) or not job.is_dir(follow_symlinks=False):
                    continue
                try:
                    job_fd = os.open(job.name, directory_flags, dir_fd=root_fd)
                except FileNotFoundError:
                    continue
                try:
                    try:
                        info = os.stat("video", dir_fd=job_fd, follow_symlinks=False)
                    except FileNotFoundError:
                        continue
                    if not stat.S_ISREG(info.st_mode) or info.st_dev != device or info.st_nlink != 1:
                        continue
                    totals["video_files"] += 1
                    if info.st_mtime_ns > cutoff_ns:
                        continue
                    totals["eligible_files"] += 1
                    totals["eligible_bytes"] += info.st_size
                    if apply:
                        # New API publishes video by rename and does not rewrite completed results.
                        os.unlink("video", dir_fd=job_fd)
                        totals["deleted_files"] += 1
                finally:
                    os.close(job_fd)
    finally:
        os.close(root_fd)
    return totals


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--apply", action="store_true", help="Remove expired files, only when explicitly enabled")
    args = parser.parse_args()
    if socket.gethostname().split(".", 1)[0] != "ser177572288603" or os.geteuid() != 0:
        parser.exit(2, "Expected US2 and root; nothing was changed.\n")
    if args.apply and not ENABLE_FILE.is_file():
        parser.exit(2, "Retention is disabled; nothing was changed.\n")
    cutoff_ns = time.time_ns() - RETENTION_NS
    totals = expire_videos(VIDEO_ROOT, cutoff_ns, apply=args.apply)
    print(json.dumps({"mode": "apply" if args.apply else "preview", "retention_days": 14, **totals}))


if __name__ == "__main__":
    main()
