# Third-party materials / 第三方材料

[Apache-2.0](../LICENSE) covers original project code and documentation.
Upstream material retains its own terms. Keep [NOTICE](../NOTICE) and
[THIRD_PARTY_NOTICES.txt](../THIRD_PARTY_NOTICES.txt) with redistributions.

项目原创代码和文档采用 Apache-2.0。第三方材料保留原有授权。再分发时请保留项目声明和第三方许可文本。

## Go

The inventory includes every module required in go.mod, including indirect
and test dependencies. A module entry does not imply that every target links
it. The Go runtime and standard library use the Go BSD license. The module
licenses reviewed here are Apache-2.0, MIT, BSD-2-Clause, BSD-3-Clause and ISC.
YAML includes MIT and Apache-2.0 components. Sonic also distributes Boost
Software License 1.0 notices. Keep their attribution and license texts intact.

清单覆盖 go.mod 声明的全部直接和间接依赖，包括仅在测试或部分架构使用的模块。
YAML 同时包含 MIT 与 Apache-2.0 组件。Sonic 附带 Boost 等许可。升级依赖后应检查
新增条款和源码中的例外声明，再更新清单。自动比对仅检查清单是否与依赖同步。

## Container / 容器

The unmodified CA bundle comes from Alpine's ca-certificates-bundle package
(MPL-2.0 AND MIT). The image records its package version and source archive
URL in /licenses/ca-source.txt. See the [Alpine recipe](https://gitlab.alpinelinux.org/alpine/aports/-/tree/master/main/ca-certificates),
[upstream source](https://gitlab.alpinelinux.org/alpine/ca-certificates) and
[MPL-2.0](MPL-2.0.txt). The bundle is a separate data file.

容器中的 CA 证书包是独立数据文件，原样复制自 Alpine。镜像内的
`/licenses/ca-source.txt` 提供对应版本和源文件下载地址。

## Diagrams / 架构图

The [Archify exports](../docs/diagrams/) retain their embedded notices for
the renderer, fonts (including JetBrains Mono and Excalifont under SIL OFL
1.1), icons and marks. Preserve the embedded notices when copying SVG files.
No trademark rights are granted.

Archify 导出的 SVG 随文件保留渲染器、字体、图标和标识的声明。复制时请勿移除。
本项目不授予商标使用权。
