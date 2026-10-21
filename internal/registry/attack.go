package registry

import "strings"

// Tactic adalah kolom MITRE ATT&CK Enterprise tempat sebuah teknik berada.
//
// Manifest tool sudah membawa MitreID dan MitreName, tetapi tidak membawa
// taktik: satu teknik hanya punya satu taktik utama, jadi menuliskannya di
// 65 manifest akan menggandakan fakta yang sama 65 kali dan pasti ada yang
// salah ketik. Tabel ini adalah satu-satunya sumbernya.
type Tactic string

const (
	TacticReconnaissance    Tactic = "Reconnaissance"
	TacticResourceDev       Tactic = "Resource Development"
	TacticInitialAccess     Tactic = "Initial Access"
	TacticExecution         Tactic = "Execution"
	TacticPersistence       Tactic = "Persistence"
	TacticPrivEscalation    Tactic = "Privilege Escalation"
	TacticDefenseEvasion    Tactic = "Defense Evasion"
	TacticCredentialAccess  Tactic = "Credential Access"
	TacticDiscovery         Tactic = "Discovery"
	TacticLateralMovement   Tactic = "Lateral Movement"
	TacticCollection        Tactic = "Collection"
	TacticCommandAndControl Tactic = "Command and Control"
	TacticExfiltration      Tactic = "Exfiltration"
	TacticImpact            Tactic = "Impact"
)

// TacticOrder adalah urutan kolom matriks menurut ATT&CK Enterprise.
// Urutan ini bermakna: matriks dibaca kiri-ke-kanan sebagai kemajuan
// serangan, bukan sebagai daftar abjad.
var TacticOrder = []Tactic{
	TacticReconnaissance,
	TacticResourceDev,
	TacticInitialAccess,
	TacticExecution,
	TacticPersistence,
	TacticPrivEscalation,
	TacticDefenseEvasion,
	TacticCredentialAccess,
	TacticDiscovery,
	TacticLateralMovement,
	TacticCollection,
	TacticCommandAndControl,
	TacticExfiltration,
	TacticImpact,
}

// techniqueTactics memetakan teknik ke taktiknya. Sub-teknik tidak
// didaftarkan bila taktiknya sama dengan induknya — TacticFor menurunkan
// induk dari ID, sehingga T1590.002 ikut Reconnaissance tanpa entri
// terpisah. Entri sub-teknik hanya perlu ada bila ia menyimpang dari
// induknya; saat ini tidak ada.
var techniqueTactics = map[string]Tactic{
	// Reconnaissance
	"T1589": TacticReconnaissance, // Gather Victim Identity Information
	"T1590": TacticReconnaissance, // Gather Victim Network Information
	"T1592": TacticReconnaissance, // Gather Victim Host Information
	"T1593": TacticReconnaissance, // Search Open Websites/Domains
	"T1594": TacticReconnaissance, // Search Victim-Owned Websites
	"T1595": TacticReconnaissance, // Active Scanning
	"T1596": TacticReconnaissance, // Search Open Technical Databases
	"T1597": TacticReconnaissance, // Search Closed Sources
	"T1598": TacticReconnaissance, // Phishing for Information

	// Resource Development
	"T1583": TacticResourceDev, // Acquire Infrastructure
	"T1584": TacticResourceDev, // Compromise Infrastructure
	"T1585": TacticResourceDev, // Establish Accounts
	"T1586": TacticResourceDev, // Compromise Accounts
	"T1587": TacticResourceDev, // Develop Capabilities
	"T1588": TacticResourceDev, // Obtain Capabilities
	"T1608": TacticResourceDev, // Stage Capabilities

	// Initial Access
	"T1078": TacticInitialAccess, // Valid Accounts
	"T1091": TacticInitialAccess, // Replication Through Removable Media
	"T1133": TacticInitialAccess, // External Remote Services
	"T1189": TacticInitialAccess, // Drive-by Compromise
	"T1190": TacticInitialAccess, // Exploit Public-Facing Application
	"T1195": TacticInitialAccess, // Supply Chain Compromise
	"T1199": TacticInitialAccess, // Trusted Relationship
	"T1200": TacticInitialAccess, // Hardware Additions
	"T1566": TacticInitialAccess, // Phishing

	// Execution
	"T1047": TacticExecution, // Windows Management Instrumentation
	"T1053": TacticExecution, // Scheduled Task/Job
	"T1059": TacticExecution, // Command and Scripting Interpreter
	"T1072": TacticExecution, // Software Deployment Tools
	"T1203": TacticExecution, // Exploitation for Client Execution
	"T1204": TacticExecution, // User Execution
	"T1559": TacticExecution, // Inter-Process Communication
	"T1569": TacticExecution, // System Services
	"T1610": TacticExecution, // Deploy Container
	"T1651": TacticExecution, // Cloud Administration Command

	// Persistence
	"T1037": TacticPersistence, // Boot or Logon Initialization Scripts
	"T1098": TacticPersistence, // Account Manipulation
	"T1136": TacticPersistence, // Create Account
	"T1505": TacticPersistence, // Server Software Component
	"T1542": TacticPersistence, // Pre-OS Boot
	"T1543": TacticPersistence, // Create or Modify System Process
	"T1546": TacticPersistence, // Event Triggered Execution
	"T1547": TacticPersistence, // Boot or Logon Autostart Execution
	"T1554": TacticPersistence, // Compromise Host Software Binary

	// Privilege Escalation
	"T1055": TacticPrivEscalation, // Process Injection
	"T1068": TacticPrivEscalation, // Exploitation for Privilege Escalation
	"T1134": TacticPrivEscalation, // Access Token Manipulation
	"T1548": TacticPrivEscalation, // Abuse Elevation Control Mechanism

	// Defense Evasion
	"T1014": TacticDefenseEvasion, // Rootkit
	"T1027": TacticDefenseEvasion, // Obfuscated Files or Information
	"T1036": TacticDefenseEvasion, // Masquerading
	"T1070": TacticDefenseEvasion, // Indicator Removal
	"T1112": TacticDefenseEvasion, // Modify Registry
	"T1140": TacticDefenseEvasion, // Deobfuscate/Decode Files or Information
	"T1202": TacticDefenseEvasion, // Indirect Command Execution
	"T1218": TacticDefenseEvasion, // System Binary Proxy Execution
	"T1222": TacticDefenseEvasion, // File and Directory Permissions Modification
	"T1497": TacticDefenseEvasion, // Virtualization/Sandbox Evasion
	"T1550": TacticDefenseEvasion, // Use Alternate Authentication Material
	"T1553": TacticDefenseEvasion, // Subvert Trust Controls
	"T1562": TacticDefenseEvasion, // Impair Defenses
	"T1564": TacticDefenseEvasion, // Hide Artifacts
	"T1574": TacticDefenseEvasion, // Hijack Execution Flow
	"T1620": TacticDefenseEvasion, // Reflective Code Loading
	"T1622": TacticDefenseEvasion, // Debugger Evasion

	// Credential Access
	"T1003": TacticCredentialAccess, // OS Credential Dumping
	"T1040": TacticCredentialAccess, // Network Sniffing
	"T1056": TacticCredentialAccess, // Input Capture
	"T1110": TacticCredentialAccess, // Brute Force
	"T1212": TacticCredentialAccess, // Exploitation for Credential Access
	"T1528": TacticCredentialAccess, // Steal Application Access Token
	"T1539": TacticCredentialAccess, // Steal Web Session Cookie
	"T1552": TacticCredentialAccess, // Unsecured Credentials
	"T1555": TacticCredentialAccess, // Credentials from Password Stores
	"T1557": TacticCredentialAccess, // Adversary-in-the-Middle
	"T1606": TacticCredentialAccess, // Forge Web Credentials
	"T1621": TacticCredentialAccess, // Multi-Factor Authentication Request Generation

	// Discovery
	"T1010": TacticDiscovery, // Application Window Discovery
	"T1012": TacticDiscovery, // Query Registry
	"T1016": TacticDiscovery, // System Network Configuration Discovery
	"T1018": TacticDiscovery, // Remote System Discovery
	"T1033": TacticDiscovery, // System Owner/User Discovery
	"T1046": TacticDiscovery, // Network Service Discovery
	"T1049": TacticDiscovery, // System Network Connections Discovery
	"T1057": TacticDiscovery, // Process Discovery
	"T1069": TacticDiscovery, // Permission Groups Discovery
	"T1082": TacticDiscovery, // System Information Discovery
	"T1083": TacticDiscovery, // File and Directory Discovery
	"T1087": TacticDiscovery, // Account Discovery
	"T1120": TacticDiscovery, // Peripheral Device Discovery
	"T1135": TacticDiscovery, // Network Share Discovery
	"T1201": TacticDiscovery, // Password Policy Discovery
	"T1518": TacticDiscovery, // Software Discovery
	"T1526": TacticDiscovery, // Cloud Service Discovery
	"T1613": TacticDiscovery, // Container and Resource Discovery
	"T1614": TacticDiscovery, // System Location Discovery

	// Lateral Movement
	"T1021": TacticLateralMovement, // Remote Services
	"T1080": TacticLateralMovement, // Taint Shared Content
	"T1210": TacticLateralMovement, // Exploitation of Remote Services
	"T1534": TacticLateralMovement, // Internal Spearphishing
	"T1563": TacticLateralMovement, // Remote Service Session Hijacking
	"T1570": TacticLateralMovement, // Lateral Tool Transfer

	// Collection
	"T1005": TacticCollection, // Data from Local System
	"T1025": TacticCollection, // Data from Removable Media
	"T1039": TacticCollection, // Data from Network Shared Drive
	"T1074": TacticCollection, // Data Staged
	"T1113": TacticCollection, // Screen Capture
	"T1114": TacticCollection, // Email Collection
	"T1115": TacticCollection, // Clipboard Data
	"T1119": TacticCollection, // Automated Collection
	"T1185": TacticCollection, // Browser Session Hijacking
	"T1530": TacticCollection, // Data from Cloud Storage
	"T1560": TacticCollection, // Archive Collected Data
	"T1602": TacticCollection, // Data from Configuration Repository

	// Command and Control
	"T1001": TacticCommandAndControl, // Data Obfuscation
	"T1008": TacticCommandAndControl, // Fallback Channels
	"T1071": TacticCommandAndControl, // Application Layer Protocol
	"T1090": TacticCommandAndControl, // Proxy
	"T1092": TacticCommandAndControl, // Communication Through Removable Media
	"T1095": TacticCommandAndControl, // Non-Application Layer Protocol
	"T1102": TacticCommandAndControl, // Web Service
	"T1104": TacticCommandAndControl, // Multi-Stage Channels
	"T1105": TacticCommandAndControl, // Ingress Tool Transfer
	"T1132": TacticCommandAndControl, // Data Encoding
	"T1219": TacticCommandAndControl, // Remote Access Software
	"T1568": TacticCommandAndControl, // Dynamic Resolution
	"T1571": TacticCommandAndControl, // Non-Standard Port
	"T1572": TacticCommandAndControl, // Protocol Tunneling
	"T1573": TacticCommandAndControl, // Encrypted Channel
	"T1665": TacticCommandAndControl, // Hide Infrastructure

	// Exfiltration
	"T1011": TacticExfiltration, // Exfiltration Over Other Network Medium
	"T1020": TacticExfiltration, // Automated Exfiltration
	"T1029": TacticExfiltration, // Scheduled Transfer
	"T1030": TacticExfiltration, // Data Transfer Size Limits
	"T1041": TacticExfiltration, // Exfiltration Over C2 Channel
	"T1048": TacticExfiltration, // Exfiltration Over Alternative Protocol
	"T1052": TacticExfiltration, // Exfiltration Over Physical Medium
	"T1537": TacticExfiltration, // Transfer Data to Cloud Account
	"T1567": TacticExfiltration, // Exfiltration Over Web Service

	// Impact
	"T1485": TacticImpact, // Data Destruction
	"T1486": TacticImpact, // Data Encrypted for Impact
	"T1489": TacticImpact, // Service Stop
	"T1490": TacticImpact, // Inhibit System Recovery
	"T1491": TacticImpact, // Defacement
	"T1498": TacticImpact, // Network Denial of Service
	"T1499": TacticImpact, // Endpoint Denial of Service
	"T1529": TacticImpact, // System Shutdown/Reboot
	"T1531": TacticImpact, // Account Access Removal
	"T1561": TacticImpact, // Disk Wipe
	"T1565": TacticImpact, // Data Manipulation
	"T1657": TacticImpact, // Financial Theft
}

// TacticFor mengembalikan taktik untuk sebuah teknik ATT&CK. Sub-teknik
// (T1590.002) mewarisi taktik induknya (T1590). String kosong berarti
// teknik itu tidak dikenal — UI menampilkannya sebagai "Unmapped"
// alih-alih menebak kolom, karena menebak akan membuat matriks berbohong.
func TacticFor(id string) Tactic {
	id = strings.TrimSpace(id)
	if id == "" {
		return ""
	}
	if t, ok := techniqueTactics[id]; ok {
		return t
	}
	if i := strings.IndexByte(id, '.'); i > 0 {
		return techniqueTactics[id[:i]]
	}
	return ""
}

// TacticRankOf mengembalikan indeks kolom taktik menurut TacticOrder,
// atau -1 bila tekniknya tidak dikenal. UI memakai angka ini untuk
// mengurutkan kolom tanpa menyimpan salinan TacticOrder sendiri.
func TacticRankOf(id string) int {
	t := TacticFor(id)
	if t == "" {
		return -1
	}
	for i, candidate := range TacticOrder {
		if candidate == t {
			return i
		}
	}
	return -1
}
