"""Wheel 构建配置。

pyproject.toml 提供包元数据和源码布局；这里只按 GOFD_WHEEL_PLATFORM 覆盖
bdist_wheel 的平台标签，使同一份源码能产出各平台的 wheel。未设置该变量时
构建通用 wheel（用于源码分发和不支持的平台）。
"""

from __future__ import annotations

import os

from setuptools import setup

options = {}
platform = os.environ.get("GOFD_WHEEL_PLATFORM")
if platform:
    options["bdist_wheel"] = {"plat_name": platform}
setup(options=options)
