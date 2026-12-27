# Python 版后端（v1.4.0，保留回滚）

Go 版（v1.5.0，cmd/twin）接口与本版完全兼容，SQLite 库可直接共用。
回滚：把本目录 server.py 与 app/ 拷回项目根目录，启动命令改回
`python3 server.py --host 0.0.0.0`，render.yaml runtime 改回 python 即可。
