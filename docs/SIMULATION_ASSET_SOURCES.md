# V1.0 仿真教学样板：新增素材来源及使用边界

记录日：2026-12-27。仅适用于本工程自建教学样板，不代表任何已运行或已测绘工厂。
所有设备、布局、点位、工艺连接和模型尺寸均为仿真假设与通用工业设备视觉示意；
未使用任何厂牌商标、商业 CAD、厂区照片、专有模型或现场数据，不能用于实际设备选型、
工艺设计、压力管路设计、卫生合规验证、设备操作或厂区测量。

## 1. 原创 Blender 设备几何（非外部下载）

本工程以 Blender 5.2.2 LTS 无界面运行原创脚本 `tools/build_studio_equipment.py`，
由程序创建网格、装配层次和材质，再经 Blender glTF 2.0 GLB 导出。脚本不需外网；
Z-up、米制，模型根原点设于地面中心，所有模型底部 Z=0。按语义装配合批，避免每个小零件独占节点。

复现命令（Windows PowerShell，工程根目录）：

```powershell
& 'C:\Program Files\Blender Foundation\Blender 5.2\blender.exe' -b --factory-startup --python-exit-code 1 --python tools/build_studio_equipment.py
```

也可在上述命令末尾追加 `-- --out PATH` 将三个 GLB 输出到其他目录。脚本只生成这三个新资产，不修改旧 GLB。

| 本地文件（assets/glb/） | 模型用途 / 语义装配 | 导出网格包围盒实测 X/Y/Z（m） | 三角面 / 网格节点 | 大小（bytes） | SHA-256 |
|---|---|---:|---:|---:|---|
| sanitaryskid.glb | 通用双卫生泵阀撬；焊接支架、两组泵电机、圆弧管汇、阀、仪表、控制面板 | 3.520 × 2.135 × 1.855 | 12,124 / 5 | 303,224 | C0D9A2BD2FB21B6071F464F99951FE05F557D630EC1A5D29B350C2BA02FEF004 |
| cipdualskid.glb | 立式双罐清洗模块；双罐壳体、支脚、视觉级液位计与圆弧清洗管汇、泵、控制柜 | 4.520 × 2.435 × 3.120 | 15,524 / 6 | 368,796 | 48DA3C6FF8D46E5C9097554C96CDC3E6F3C306F525F6960BD9398AAC3F681EC9 |
| platecoolerskid.glb | 板片换热/循环模块；压板、重复板片、拉杆、支架、循环泵、管汇与控制面板 | 3.920 × 2.235 × 2.150 | 11,376 / 5 | 325,020 | A5E58376C5AF0443E3D2317CCF35E48BA8319B83ECFB0DF22C9A3F04F47FAD9A |

表中“实测”指 Blender 对脚本生成的模型包围盒测量结果，而非任何物理设备实测或厂家额定尺寸。
脚本为视觉比例自行设定尺寸、材质、轮廓及零部件数；无现场测量、无厂商 CAD 导入。
资产记录的三角面数/大小为本次导出结果，脚本硬预算每个 ≤24,000 三角面、<2MiB；
检查 GLB 魔数、版本2、文件长度和 JSON 块、语义根节点、无外部纹理 URI、无必需扩展。
未引入动画、外部贴图、外部模型或第三方网格。

### 1.1 技术原理参考（仅阅读资料，非素材授权）

下列页面于 2026-12-27 浏览核对。其技术原理、一般设备形态仅用于理解模拟可视构件；未下载/复刻图片、商业 3D、商标或规格表。
这些网站内容不是本工程的 CC0 资产，引用不表示许可、合作或厂家认证。

- Tetra Pak, *Dairy Processing Handbook*, [Designing a process line](https://dairyprocessinghandbook.tetrapak.com/chapter/designing-process-line)：理解乳品处理过程通常采用闭合设备及管路连接，启发通用模型中可见管路与模块关系。
- Tetra Pak, [Pumps](https://dairyprocessinghandbook.tetrapak.com/chapter/pumps)：理解泵与过程设备之间的一般结构关系，泵体/驱动/管路均自主建模。
- Tetra Pak, [Tanks](https://dairyprocessinghandbook.tetrapak.com/chapter/tanks)；[Cleaning of dairy equipment](https://dairyprocessinghandbook.tetrapak.com/chapter/cleaning-dairy-equipment)：理解液体储罐与就地清洗的概念，启发双罐和管汇视觉模块；双罐数量、布局及视觉连接为教学假设，不是正式清洗站配置。
- Tetra Pak, [Heat exchangers](https://dairyprocessinghandbook.tetrapak.com/chapter/heat-exchangers)：理解板式换热器的板片组件结构；板片数量、外形、流体回路为自主视觉示意。
- Alfa Laval, [LKH centrifugal pumps](https://www.alfalaval.com/products/fluid-handling/pumps/centrifugal-pumps/lkh/)：用于确认卫生离心泵包含驱动电机和泵送组件的通用构造；不使用品牌、产品外观的精确复制、性能参数或型号。

## 2. 实际下载、许可核验的外部地坪颜色图

**源素材**：[ambientCG Concrete 048](https://ambientcg.com/view?id=Concrete048)。该页说明为表面摄影测量素材，
标签含工业、地坪；官方 [License](https://docs.ambientcg.com/license/) 页面确认素材文件适用
[Creative Commons CC0 1.0 Universal](https://creativecommons.org/publicdomain/zero/1.0/)。
源素材页、许可说明均于 2026-12-27 实际浏览核对。CC0 可用于本地项目及分发，不要求署名；本工程保留来源记录。

- 实际下载：[Concrete048_1K-JPG.zip](https://ambientcg.com/get?file=Concrete048_1K-JPG.zip)（官方分发地址）。
- 原 ZIP SHA-256：`AF13B985A7A72C89F2A8E0C8EF5651A8F13126BF792B5CA5F6A0861712156DF6`。
- ZIP 中仅取 `Concrete048_1K-JPG_Color.jpg`，未运行或提取任何 Blender 文件、USD、脚本及其余 PBR 通道。
- 工程本地文件：`assets/textures/concrete048-color.jpg`（直接提取、未重采样；JPEG 1024 × 1024、1,126,366 bytes）。
- 本地文件 SHA-256：`1BF2156B86866732660E6D3CCD1942598AC2B9E73A9BB97A23763574AC4D7722`。
- 已检查本地图像可解码且宽高为 1024 × 1024；只作地坪视觉颜色贴图。无在线运行时 CDN、下载、第三方 API 或工厂资料外发。
- Attribution (voluntary): Concrete 048 from ambientCG.com — Creative Commons CC0 1.0 Universal.

地坪图不是工厂原始照片。纹理实际尺寸适用性、重复比例、摩擦特性、耐药/耐磨等均未现场验证。

## 3. 集成与现场边界

新资产应以明确的本地资产 ID 注册，经项目模型/贴图质量门禁与访客授权路径处理。
不可将模拟教学模块误标为已审核工厂实景；不得自动发布或把仿真假点位当真实点位。
发布与参观端始终遵从正式/演示、资产授权规则，无运行时外网依赖；
真实工厂的尺寸、CAD、授权照片、材质、流体回路、操作步骤和设备位置需现场确认后人工替换/配置。

补充视觉验证：三套最终 GLB 由 Blender 5.2.2 独立重新导入，Workbench 正交相机实际渲染（非模型脚本直接截图），预览文件位于与工程分离的审核目录 D:\yili\code\3D-platform-qa10-review\blender-original-equipment-preview.png，仅用于视觉 QA，不属于部署资产。


## 4. V1.1 仓储教学模块新增（2026-12-27）

新增原创通用双跨三层货架：`assets/glb/palletrack.glb`，由 Blender 5.2.2 LTS
真实建模/导出，制作脚本 `tools/build_studio_warehouse.py`。运行方式与上一节相同，换用该脚本即可；
可附加 `-- --out PATH`。脚本读取已核验的本地纸板色图，不需联网。

模型包含立柱、斜撑、横梁、支撑轨、简化地脚/视觉防护件、无标木托盘、无标纸箱和空位，
全体为原创几何。Blender 对模型网格包围盒量得 5.600 × 1.405 × 4.460 m；底部 Z=0、
根位于地面中央、7 个网格节点（8 个 glTF 节点）、7,440 三角面。最终 GLB 1,632,128 bytes，
SHA-256 `A07B0F03F76FB91C0BFA0DC64A9EADC4FE72957AAADB8FE1F83D5DE7DFB71484`；
仅含一张内嵌 JPEG 颜色贴图（1024 × 1024），无外部 URI 或必需扩展。
通过生成器 GLB 文件头、版本2、内部 JSON 块、图像内嵌条件、文件大小及网格面数约束校验，
并由 Blender 5.2.2 独立重新导入和实际 Workbench 渲染目检。
审核图：`D:\yili\code\3D-platform-qa11-review\blender-original-palletrack-preview.png`（1200 × 950，仅 QA、独立于部署资产）。

### 4.1 通用形态/尺度依据（2026-12-27 浏览核对，非素材授权）

- [Mecalux 仓储手册：Pallet Racking](https://www.mecalux.com/warehouse-manual/storage-systems/pallet-racking)：
  理解托盘式仓储架类别与一般结构关系；并非复制任何厂商商业 CAD、图片、具体货架设计或尺寸。
- [EPAL Euro Pallet 官方规格](https://www.epal-pallets.org/eu-en/load-carriers/epal-euro-pallet/)：
  公开规格 1200 × 800 × 144 mm 仅作为模型中的木托盘外包络尺度依据，
  模型不使用 EPAL 品牌、标记、认证、合规暗示、制造图或载重数据。所有木构件以视觉示意建模。

货架外包络、梁柱、层高、纸箱、载荷摆放数量和空位均为教学设定，非物理实测或真实库存。
不得用于货架制造、仓储结构承载、安全/防撞、消防、库存或物流实际决策。

### 4.2 内嵌纸箱材质（实际官方下载，CC0 1.0）

- [ambientCG Cardboard 002](https://ambientcg.com/view?id=Cardboard002)；[官方 CC0 1.0 许可说明](https://docs.ambientcg.com/license/)
  均于 2026-12-27 浏览核对。素材由程序化方式生成。
- 官方下载：[Cardboard002_1K-JPG.zip](https://ambientcg.com/get?file=Cardboard002_1K-JPG.zip)，
  ZIP SHA-256 `C9E666F77D36889873C5E9CFCDD470F153802AC3025CB0D3F765B64725184F2C`。
- 仅提取 `Cardboard002_1K-JPG_Color.jpg`，本地提供可复现制作输入 `assets/textures/cardboard002-color.jpg`，
  原图 JPEG 1024 × 1024、1,099,104 bytes，SHA-256 `94443EC58D123A5BB99A54AE21BEB53CE6A70247F52035688678625A31CBDDDE`。
  已用 Windows 图像解码检验宽高，不包含 ZIP 里的其他文件。
- Blender GLB 内已内嵌同源图像，运行时无需通过外部地址或通过单独原图 URL 读取；
  GLB 导出过程可能重新编码 JPEG，GLB 自身哈希见上，源原图哈希不变。
- Voluntary attribution: Cardboard 002 from ambientCG.com — Creative Commons CC0 1.0 Universal。

工具使用官方公开素材下载，无现场资料外发或运行时外链。新增模型/原图与旧教学资产分离，
不自动发布、不修改旧版模型哈希、不连接真实库存和厂区数据。


## 5. V1.2 通用乳品样板（仅拓扑/用途参考，无新增第三方图像）

新增独立教学项目预设，不下载或嵌入商业设备图片、厂商CAD、实测图、品牌或实际参数。已有原创 Blender GLB、已验证 CC0 地坪/内嵌纸板资产保持原文件；通用工艺故事采用公开 Tetra Pak Dairy Processing Handbook 的乳品类别/设备用途参考：[巴氏/ESL乳](https://dairyprocessinghandbook.tetrapak.com/chapter/pasteurized-and-esl-dairy-products)、[发酵乳](https://dairyprocessinghandbook.tetrapak.com/chapter/fermented-milk-products)、[清洗乳品设备](https://dairyprocessinghandbook.tetrapak.com/chapter/cleaning-dairy-equipment)，公共工程、仓储参考见上节。此处只依据公开事实与通用设备类别，不复刻商用资料。车间/设备占地、数量与相对布局为原创教学假设，非实际工厂平面、安全或卫生验证、产能、库存或生产状态；不自动创建点位。


## V1.3 教学场景装饰及设备用途

无新增第三方图纸、品牌、模型/照片或外链。仍使用V1.2已有原创Blender设备和建筑GLB、已记录CC0地坪/纸板；16台设备、3车间不变。新增独立程序化低多边形园区教学展示装饰（道路、入口、停车/装卸示意、绿化、通用标识）而非新增设备模型，计入既有WebGL预算，不修改项目格网或实物/工厂平面。仅展示符合已发布/批准范围的永久示意样板。设备用途与三站通用故事依据已核对公开Tetra Pak乳品手册与前述仓储/公共工程参考，属于易懂介绍，不是厂商复制、实际连接/流程/产能、卫生安全或操作指导。原模型几何、设计占地及未实测分开标识；所有实际厂信息必须授权素材和现场核对。
