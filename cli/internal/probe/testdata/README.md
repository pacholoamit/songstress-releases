# Probe answers

Each `.json` file is one line as the Songstress image's folder check
(`songstress-library-access probe /music`) prints it. The check's code is the
server's, in the songstress repository (`library_access.py`); these lines were
made with that code, never typed by hand.

**`cli_*.json`: the probe itself, run outside Docker.** The server's
`songstress-library-access probe <folder>` was run as an ordinary user on four
scratch folders. The scratch folder's path was then replaced with
`/srv/fixtures/`; nothing else was changed.

| file | folder |
| --- | --- |
| `cli_readable.json` | holds `Artist/Album/01 Song.mp3` |
| `cli_empty.json` | empty |
| `cli_noaudio.json` | holds `notes.txt` and `cover.jpg` |
| `cli_mode000.json` | holds a song, and has mode 000 |

Outside a container the probe sees no mount for the folder. So it answers
`volume` for the empty folder and the folder with no audio. The user it checks
as is "the user running the probe".

**The other files: the check's own functions, as `probe /music` calls them
inside a container.** The functions are `check_root`, then `walk` and `settle`,
then `answer`, with the user `resolve_run_user` picks for `PUID=1000`,
`PGID=1000`. `/music` stands for a `:ro` bind mount of `/srv/music` from an ext4
disk, and `SONGSTRESS_MUSIC_HOST_DIR=/srv/music`.

- **`ok`, `empty`, `no_audio`, `permission`, `links_only`.** Kernel answers for
  a scratch folder: readable, empty, no audio, mode 000, and only a symlink to
  an album elsewhere. `/music` is mapped onto that folder.
- **`selinux`, `rootless`, `share_owner`, `share_down`, `host_privacy`.** The
  `stat`, `scandir` and `/proc` answers are set by hand, the way the server's
  own tests set them:
  - `selinux`: EACCES on xfs, with a container SELinux label.
  - `rootless`: EACCES, with the uid map of a user namespace.
  - `share_owner`: EACCES on nfs4, in a folder owned by 1001 with mode 700.
  - `share_down`: EIO on nfs4.
  - `host_privacy`: EPERM on Docker Desktop's fakeowner.

**`docker_mount_refused.txt`: Docker, not the probe.** What `docker run` printed
for the check on Docker Desktop for Mac when the music folder had mode 000: the
daemon refused to mount it, so the probe never ran, and Docker exited 126. The
folder's path was then replaced with `/Volumes/Music/m000`; nothing else was
changed.

The answers of an image that has no probe are not files: they are in
`probe_test.go`. v0.45.0 to v0.57.0 print the program's usage and exit 2; this
was taken by running v0.57.0's `library_access.py` with `probe /music`. Before
v0.45.0 the program does not exist, and Docker exits 127.
