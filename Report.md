# Project 3 — NR Dual Connection

GitHub repository: [ki225/pj3-dc](https://github.com/ki225/pj3-dc)

## 敘述雙 PDU session 建立方式

先改資料結構，讓同一台 UE 能保存兩條 PDU session 的狀態。

接著調整建立與轉送流程。阿單 RAN 模式 master gNB 的 `staticNrdc` 和 UE 的 `nrdc.enable` 都為 `false`。

1. 原本 UE 註冊後只送一次固定使用 ID `4` 的 NAS Establishment Request，gNB 也只處理一次。修改後，UE 註冊一次，沿用同一條控制面連線，依序送出 PDU Session ID `4` 和 `5` 的 NAS Establishment Request，gNB 依 Session ID 分別處理兩次建立。兩條 session 都請求 `internet` DNN 和 `SST=1、SD=010203` 的 slice。
2. 原本 UE 只從一份 Establishment Accept 取得 IPv4 位址，並建立一個 TUN。修改後，UE 將兩次 Establishment Accept 取得的 IPv4 位址分別設定到 `ueTun0` 和 `ueTun1`。
3. 原本 UE 與 master gNB 只使用一個資料面 UDP port。修改後，`ueTun0` 和 `ueTun1` 各使用一個 UDP socket，分別連到 `10.0.2.3:31414` 和 `10.0.2.3:31416`。上行時，gNB 依 UDP 端點找到對應的 session 和 UL TEID，下行 gNB 依 GTP-U 封包的 DL TEID，從對應的 UDP socket 將封包送回 UE。

## 雙 PDU session 建立成功證明，包含 upf 與 ue 的 pcap 截圖

- 雙 PDU session 建立成功證明: 從 master gNB 的 N2 抓包可以看到，Session `4` 和 `5` 各有一組 NGAP PDU Session Resource Setup Request／Response。兩個 Response 回報的 N3 端點都是 master gNB 的 `10.0.1.2`。UE 日誌也分別顯示 `PDU session 4 established` 和 `PDU session 5 established`。

![單 RAN 模式下兩條 session 的 NGAP Setup Request 與 Response](images/ngap-single-ran.png)


- UE: 跑測試後可以看 `ueTun0`（`10.60.0.1`）和 `ueTun1`（`10.60.0.2`）各向 `1.1.1.1` 發出 3 個 ICMP Echo Request，並各收到 3 個 Echo Reply

![單 RAN 模式的 UE ICMP 抓包](images/ue-single-ran.png)

- UPF: GTP-U 內層可看到兩個 UE IP 的 ICMP 流量，外層 IPv4 顯示兩條流量的上下行都經過 master gNB 的 N3 位址 `10.0.1.2`。

![單 RAN 模式的 UPF GTP-U 抓包](images/upf-single-ran.png)

## 敘述雙 PDU session 做 DC 的建立方式

基於上面已完成的雙 PDU session 調整第二條 session 的建立流程讓它走 secondary gNB。

1. 將 master gNB 的 `staticNrdc` 和 UE 的 `nrdc.enable` 都設為 `true`。前者讓 master 在建立 Session `5` 時透過 Xn 交給 secondary gNB，後者讓 UE 的第二個 TUN 使用 secondary gNB 的資料面端點。
2. 原本單 RAN 時，master gNB 自己處理兩條 session 的 NGAP Setup Request。開啟 DC 後，master 在本機建立 Session `4` 的 N3 通道，將 Session `5` 的 Setup Request 透過 Xn 交給 secondary。Secondary 取出 UPF 提供的 UL TEID，分配自己的 DL TEID，再把 DL TEID 和 N3 IP `10.0.1.4` 回傳給 master，之後 Master 把這組端點放進 Session `5` 的 NGAP Setup Response 回報給 AMF，讓 UPF 能把下行封包直接送到 secondary。
3. 單 RAN 時，`ueTun1` 連到 master gNB 的 `10.0.2.3:31416`。開啟 DC 後，`ueTun1` 改連 secondary gNB 的 `10.0.2.4:31414`，`ueTun0` 則使用 master gNB 的 `10.0.2.3:31414`。兩條 session 各自透過對應的 gNB 與 UPF 雙向傳送封包。

## 雙 PDU session 做 DC 建立成功證明，包含 upf 與 ue 的 pcap 截圖

DC 的建立交握

- 第 13、14 個封包是 Session ID `4` 的 NGAP Setup Request／Response。第 14 個封包由 master gNB 回給 AMF，裡面回報的 N3 位址是 master gNB 的 `10.0.1.2`。
- 第 21 個封包是 master gNB（`10.0.1.2`）送往 secondary gNB（`10.0.1.4`）的 Xn Setup Request，裡面有 Session ID `5`
- 第 23 個封包是 secondary 在同一條 TCP 連線上送回的 Xn Setup Response

![DC 建立時 master 與 secondary gNB 的 Xn 交握](images/xn-dual-ran.png)

下面的 NGAP 抓包顯示 Session `4` 和 `5` 各收到一個 Setup Response。Session `4` 回報 master 的 N3 位址 `10.0.1.2`，Session `5` 回報 secondary 的 N3 位址 `10.0.1.4`。

![雙 RAN 模式下兩條 session 的 NGAP Setup Request 與 Response](images/ngap-dual-ran.png)


- UE: `10.60.0.1` 和 `10.60.0.2` 各送出 3 個 ICMP Echo Request，並各收到 3 個 Echo Reply，確認開啟 DC 後兩條 session 都能收發資料。

![雙 RAN 模式的 UE ICMP 抓包](images/ue-dual-ran.png)

- UPF: 對照 GTP-U 外層與內層 IPv4 位址可看到，Session `4`（`10.60.0.1`）的上下行都經 master gNB（`10.0.1.2`），Session `5`（`10.60.0.2`）的上下行都經 secondary gNB（`10.0.1.4`）。

![雙 RAN 模式的 UPF GTP-U 抓包](images/upf-dual-ran.png)
