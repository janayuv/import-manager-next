package tally

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/janayuv/import-manager-next/backend/models"
	"github.com/janayuv/import-manager-next/backend/validation"
)

const (
	defaultReadTimeout  = 10 * time.Second
	defaultWriteTimeout = 15 * time.Second
	maxResponseBytes    = 32 << 20 // 32 MiB safety cap for large ledger collections
)

// TallyPendingBill represents a bill-wise pending balance fetched read-only from Tally Prime.
type TallyPendingBill struct {
	Name           string  `json:"name"`
	LedgerName     string  `json:"ledgerName"`
	BillDate       string  `json:"billDate"`
	ClosingBalance float64 `json:"closingBalance"`
	PendingRupees  int64   `json:"pendingRupees"`
	IsDebit        bool    `json:"isDebit"`
}

// TallyExistingVoucher represents a voucher matched by a filtered TDL query in Tally Prime.
type TallyExistingVoucher struct {
	MasterID      string `json:"masterId"`
	VoucherNumber string `json:"voucherNumber"`
	VoucherType   string `json:"voucherType"`
	Date          string `json:"date"`
	Reference     string `json:"reference"`
	RemoteID      string `json:"remoteId"`
	AmountINR     int64  `json:"amountInr"`
	MatchedBy     string `json:"matchedBy"` // "REMOTEID" or "VOUCHER_FIELDS"
}

// TallyJournalBillAllocation represents one BILLALLOCATIONS.LIST entry on a fetched journal voucher ledger row.
type TallyJournalBillAllocation struct {
	Name      string  `json:"name"`
	BillType  string  `json:"billType"`
	Amount    float64 `json:"amount"`
	AmountINR int64   `json:"amountInr"`
	IsDebit   bool    `json:"isDebit"`
}

// TallyJournalLedgerEntry represents one ALLLEDGERENTRIES.LIST row on a fetched journal voucher.
type TallyJournalLedgerEntry struct {
	LedgerName      string                       `json:"ledgerName"`
	Amount          float64                      `json:"amount"`
	AmountINR       int64                        `json:"amountInr"`
	IsDebit         bool                         `json:"isDebit"`
	BillAllocations []TallyJournalBillAllocation `json:"billAllocations,omitempty"`
}

// TallyJournalVoucherRecord represents a Journal-family voucher with nested ledger entries and
// bill allocations returned by a filtered FY TDL query in Tally Prime.
type TallyJournalVoucherRecord struct {
	MasterID        string                    `json:"masterId"`
	VoucherNumber   string                    `json:"voucherNumber"`
	VoucherType     string                    `json:"voucherType"`
	Date            string                    `json:"date"`
	Reference       string                    `json:"reference"`
	PartyLedgerName string                    `json:"partyLedgerName"`
	RemoteID        string                    `json:"remoteId"`
	AmountINR       int64                     `json:"amountInr"`
	LedgerEntries   []TallyJournalLedgerEntry `json:"ledgerEntries,omitempty"`
}

// ClientOption configures optional TallyClient dependencies (e.g., DNS lookup injection in tests).
type ClientOption func(*TallyClient)

// WithHostLookup overrides net.LookupIP for testing DNS resolution and SSRF checks.
func WithHostLookup(fn func(string) ([]net.IP, error)) ClientOption {
	return func(c *TallyClient) {
		if fn != nil {
			c.lookupIP = fn
		}
	}
}

// ValidateTallyServerURL ensures rawURL uses http/https and resolves strictly to loopback or
// private RFC1918/ULA LAN IP addresses (blocking public IPs and link-local/cloud-metadata hosts).
func ValidateTallyServerURL(rawURL string) error {
	return ValidateTallyServerURLWithLookup(rawURL, net.LookupIP)
}

// ValidateTallyServerURLWithLookup validates rawURL using the provided host IP resolver.
func ValidateTallyServerURLWithLookup(rawURL string, lookup func(string) ([]net.IP, error)) error {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return fmt.Errorf("Tally server URL is required")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("invalid Tally server URL %q: %w", trimmed, err)
	}
	scheme := strings.ToLower(strings.TrimSpace(u.Scheme))
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("unsupported Tally URL scheme %q: only http and https are allowed", u.Scheme)
	}
	if u.User != nil {
		return fmt.Errorf("Tally server URL must not contain credentials")
	}
	host := strings.TrimSpace(u.Hostname())
	if host == "" {
		return fmt.Errorf("Tally server URL must include a host")
	}
	if portStr := strings.TrimSpace(u.Port()); portStr != "" {
		port, err := strconv.Atoi(portStr)
		if err != nil || port < 1 || port > 65535 {
			return fmt.Errorf("invalid Tally server port %q", portStr)
		}
	}

	if ip := net.ParseIP(host); ip != nil {
		if !isAllowedTallyIP(ip) {
			return fmt.Errorf("Tally server IP %s is not allowed: only loopback or private LAN addresses are permitted", ip.String())
		}
		return nil
	}

	if lookup == nil {
		lookup = net.LookupIP
	}
	ips, err := lookup(host)
	if err != nil {
		return fmt.Errorf("failed to resolve Tally server host %q: %w", host, err)
	}
	if len(ips) == 0 {
		return fmt.Errorf("Tally server host %q resolved to no IP addresses", host)
	}
	for _, ip := range ips {
		if !isAllowedTallyIP(ip) {
			return fmt.Errorf("Tally server host %q resolved to disallowed IP %s: only loopback or private LAN addresses are permitted", host, ip.String())
		}
	}
	return nil
}

func isAllowedTallyIP(ip net.IP) bool {
	if ip == nil {
		return false
	}
	if ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate()
}

// TallyClient communicates with Tally Prime's XML-over-HTTP server over loopback or private LAN.
type TallyClient struct {
	serverURL    string
	readTimeout  time.Duration
	writeTimeout time.Duration
	lookupIP     func(string) ([]net.IP, error)
	httpClient   *http.Client
}

// NewTallyClient validates serverURL against the loopback/private-LAN network guard and returns
// a configured TallyClient with separate read and write timeouts.
func NewTallyClient(serverURL string, readTimeout, writeTimeout time.Duration, opts ...ClientOption) (*TallyClient, error) {
	if readTimeout <= 0 {
		readTimeout = defaultReadTimeout
	}
	if writeTimeout <= 0 {
		writeTimeout = defaultWriteTimeout
	}

	c := &TallyClient{
		serverURL:    strings.TrimSpace(serverURL),
		readTimeout:  readTimeout,
		writeTimeout: writeTimeout,
		lookupIP:     net.LookupIP,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}

	if err := ValidateTallyServerURLWithLookup(c.serverURL, c.lookupIP); err != nil {
		return nil, err
	}

	dialer := &net.Dialer{Timeout: 5 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			var targetIPs []net.IP
			if ip := net.ParseIP(host); ip != nil {
				targetIPs = []net.IP{ip}
			} else {
				targetIPs, err = c.lookupIP(host)
				if err != nil {
					return nil, err
				}
			}
			if len(targetIPs) == 0 {
				return nil, fmt.Errorf("host %q resolved to no IP addresses", host)
			}
			for _, ip := range targetIPs {
				if !isAllowedTallyIP(ip) {
					return nil, fmt.Errorf("blocked connection to disallowed IP %s", ip.String())
				}
			}
			var lastErr error
			for _, ip := range targetIPs {
				conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
				if dialErr == nil {
					return conn, nil
				}
				lastErr = dialErr
			}
			return nil, lastErr
		},
	}

	c.httpClient = &http.Client{
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return fmt.Errorf("HTTP redirects are not permitted for Tally server requests")
		},
	}
	return c, nil
}

// --- Read-Only TDL Export Envelope Structs ---

type tdlExportEnvelope struct {
	XMLName xml.Name      `xml:"ENVELOPE"`
	Header  tdlExportHead `xml:"HEADER"`
	Body    tdlExportBody `xml:"BODY"`
}

type tdlExportHead struct {
	Version      int    `xml:"VERSION"`
	TallyRequest string `xml:"TALLYREQUEST"`
	Type         string `xml:"TYPE"`
	ID           string `xml:"ID"`
}

type tdlExportBody struct {
	Desc tdlExportDesc `xml:"DESC"`
}

type tdlExportDesc struct {
	StaticVariables tdlExportStaticVars `xml:"STATICVARIABLES"`
	TDL             tdlWrapper          `xml:"TDL"`
}

type tdlExportStaticVars struct {
	SVExportFormat   string `xml:"SVEXPORTFORMAT"`
	SVCurrentCompany string `xml:"SVCURRENTCOMPANY,omitempty"`
	SVFromDate       string `xml:"SVFROMDATE,omitempty"`
	SVToDate         string `xml:"SVTODATE,omitempty"`
}

type tdlWrapper struct {
	TDLMessage tdlMessage `xml:"TDLMESSAGE"`
}

type tdlMessage struct {
	Collection tdlCollection `xml:"COLLECTION"`
	System     *tdlSystem    `xml:"SYSTEM,omitempty"`
}

type tdlCollection struct {
	Name      string `xml:"NAME,attr"`
	IsModify  string `xml:"ISMODIFY,attr"`
	Type      string `xml:"TYPE"`
	ChildOf   string `xml:"CHILDOF,omitempty"`
	BelongsTo string `xml:"BELONGSTO,omitempty"`
	Fetch     string `xml:"FETCH"`
	Filter    string `xml:"FILTER,omitempty"`
}

type tdlSystem struct {
	Type    string `xml:"TYPE,attr"`
	Name    string `xml:"NAME,attr"`
	Formula string `xml:",chardata"`
}

// GetLoadedCompanies fetches all companies currently loaded in the running Tally Prime instance.
func (c *TallyClient) GetLoadedCompanies(ctx context.Context) ([]models.TallyLoadedCompany, error) {
	reqXML, err := marshalTDLExport(tdlExportEnvelope{
		Header: tdlExportHead{
			Version:      1,
			TallyRequest: "Export",
			Type:         "Collection",
			ID:           "ImpMgrLoadedCompanies",
		},
		Body: tdlExportBody{
			Desc: tdlExportDesc{
				StaticVariables: tdlExportStaticVars{
					SVExportFormat: "$$SysName:XML",
				},
				TDL: tdlWrapper{
					TDLMessage: tdlMessage{
						Collection: tdlCollection{
							Name:     "ImpMgrLoadedCompanies",
							IsModify: "No",
							Type:     "Company",
							Fetch:    "Name, GUID, BooksFrom, StartingFrom, EndingAt, CompanyNumber",
						},
					},
				},
			},
		},
	})
	if err != nil {
		return nil, err
	}

	respBytes, err := c.postXML(ctx, reqXML, c.readTimeout)
	if err != nil {
		return nil, err
	}
	if err := checkTDLExportError(respBytes); err != nil {
		return nil, err
	}

	var parsed struct {
		Body struct {
			Data struct {
				Collection struct {
					Companies []struct {
						NameAttr      string `xml:"NAME,attr"`
						Name          string `xml:"NAME"`
						GUID          string `xml:"GUID"`
						BooksFrom     string `xml:"BOOKSFROM"`
						StartingFrom  string `xml:"STARTINGFROM"`
						EndingAt      string `xml:"ENDINGAT"`
						CompanyNumber string `xml:"COMPANYNUMBER"`
					} `xml:"COMPANY"`
				} `xml:"COLLECTION"`
			} `xml:"DATA"`
		} `xml:"BODY"`
	}
	if err := xml.Unmarshal(respBytes, &parsed); err != nil {
		return nil, fmt.Errorf("parse loaded companies XML: %w", err)
	}

	companies := make([]models.TallyLoadedCompany, 0, len(parsed.Body.Data.Collection.Companies))
	for _, raw := range parsed.Body.Data.Collection.Companies {
		companies = append(companies, models.TallyLoadedCompany{
			Name:          firstNonEmpty(raw.Name, raw.NameAttr),
			GUID:          strings.TrimSpace(raw.GUID),
			BooksFrom:     normalizeTallyDateBestEffort(raw.BooksFrom),
			StartingFrom:  normalizeTallyDateBestEffort(raw.StartingFrom),
			EndingAt:      normalizeTallyDateBestEffort(raw.EndingAt),
			CompanyNumber: strings.TrimSpace(raw.CompanyNumber),
		})
	}
	return companies, nil
}

// FetchLedgers exports Ledger masters (Name, Parent, IsBillWiseOn) read-only from Tally Prime.
func (c *TallyClient) FetchLedgers(ctx context.Context, companyName string) ([]models.TallyLedger, error) {
	reqXML, err := marshalTDLExport(tdlExportEnvelope{
		Header: tdlExportHead{
			Version:      1,
			TallyRequest: "Export",
			Type:         "Collection",
			ID:           "ImpMgrLedgers",
		},
		Body: tdlExportBody{
			Desc: tdlExportDesc{
				StaticVariables: tdlExportStaticVars{
					SVExportFormat:   "$$SysName:XML",
					SVCurrentCompany: strings.TrimSpace(companyName),
				},
				TDL: tdlWrapper{
					TDLMessage: tdlMessage{
						Collection: tdlCollection{
							Name:     "ImpMgrLedgers",
							IsModify: "No",
							Type:     "Ledger",
							Fetch:    "Name, Parent, IsBillWiseOn",
						},
					},
				},
			},
		},
	})
	if err != nil {
		return nil, err
	}

	respBytes, err := c.postXML(ctx, reqXML, c.readTimeout)
	if err != nil {
		return nil, err
	}
	if err := checkTDLExportError(respBytes); err != nil {
		return nil, err
	}

	var parsed struct {
		Body struct {
			Data struct {
				Collection struct {
					Ledgers []struct {
						NameAttr     string `xml:"NAME,attr"`
						Name         string `xml:"NAME"`
						Parent       string `xml:"PARENT"`
						IsBillWiseOn string `xml:"ISBILLWISEON"`
					} `xml:"LEDGER"`
				} `xml:"COLLECTION"`
			} `xml:"DATA"`
		} `xml:"BODY"`
	}
	if err := xml.Unmarshal(respBytes, &parsed); err != nil {
		return nil, fmt.Errorf("parse ledgers XML: %w", err)
	}

	syncedAt := time.Now().UTC().Format(time.RFC3339)
	ledgers := make([]models.TallyLedger, 0, len(parsed.Body.Data.Collection.Ledgers))
	for _, raw := range parsed.Body.Data.Collection.Ledgers {
		name := firstNonEmpty(raw.Name, raw.NameAttr)
		if name == "" {
			continue
		}
		ledgers = append(ledgers, models.TallyLedger{
			Name:         name,
			ParentGroup:  strings.TrimSpace(raw.Parent),
			IsBillwiseOn: parseTallyBool(raw.IsBillWiseOn),
			SyncedAt:     syncedAt,
		})
	}
	return ledgers, nil
}

// FetchVoucherTypes exports VoucherType masters (Name, Parent, NumberingMethod) read-only from Tally Prime.
func (c *TallyClient) FetchVoucherTypes(ctx context.Context, companyName string) ([]models.TallyVoucherType, error) {
	reqXML, err := marshalTDLExport(tdlExportEnvelope{
		Header: tdlExportHead{
			Version:      1,
			TallyRequest: "Export",
			Type:         "Collection",
			ID:           "ImpMgrVoucherTypes",
		},
		Body: tdlExportBody{
			Desc: tdlExportDesc{
				StaticVariables: tdlExportStaticVars{
					SVExportFormat:   "$$SysName:XML",
					SVCurrentCompany: strings.TrimSpace(companyName),
				},
				TDL: tdlWrapper{
					TDLMessage: tdlMessage{
						Collection: tdlCollection{
							Name:     "ImpMgrVoucherTypes",
							IsModify: "No",
							Type:     "Voucher Type",
							Fetch:    "Name, Parent, NumberingMethod",
						},
					},
				},
			},
		},
	})
	if err != nil {
		return nil, err
	}

	respBytes, err := c.postXML(ctx, reqXML, c.readTimeout)
	if err != nil {
		return nil, err
	}
	if err := checkTDLExportError(respBytes); err != nil {
		return nil, err
	}

	var parsed struct {
		Body struct {
			Data struct {
				Collection struct {
					VoucherTypes []struct {
						NameAttr        string `xml:"NAME,attr"`
						Name            string `xml:"NAME"`
						Parent          string `xml:"PARENT"`
						NumberingMethod string `xml:"NUMBERINGMETHOD"`
					} `xml:"VOUCHERTYPE"`
				} `xml:"COLLECTION"`
			} `xml:"DATA"`
		} `xml:"BODY"`
	}
	if err := xml.Unmarshal(respBytes, &parsed); err != nil {
		return nil, fmt.Errorf("parse voucher types XML: %w", err)
	}

	syncedAt := time.Now().UTC().Format(time.RFC3339)
	vtypes := make([]models.TallyVoucherType, 0, len(parsed.Body.Data.Collection.VoucherTypes))
	for _, raw := range parsed.Body.Data.Collection.VoucherTypes {
		name := firstNonEmpty(raw.Name, raw.NameAttr)
		if name == "" {
			continue
		}
		vtypes = append(vtypes, models.TallyVoucherType{
			Name:            name,
			ParentType:      strings.TrimSpace(raw.Parent),
			NumberingMethod: strings.TrimSpace(raw.NumberingMethod),
			SyncedAt:        syncedAt,
		})
	}
	return vtypes, nil
}

// FetchPendingBills queries pending bill-by-bill balances for a single ledger (used for Agst Ref validation).
func (c *TallyClient) FetchPendingBills(ctx context.Context, companyName, ledgerName string) ([]TallyPendingBill, error) {
	ledger := strings.TrimSpace(ledgerName)
	if ledger == "" {
		return nil, fmt.Errorf("ledger name is required to fetch pending bills")
	}

	formula := fmt.Sprintf(`$Parent = "%s"`, escapeTDLString(ledger))
	reqXML, err := marshalTDLExport(tdlExportEnvelope{
		Header: tdlExportHead{
			Version:      1,
			TallyRequest: "Export",
			Type:         "Collection",
			ID:           "ImpMgrPendingBills",
		},
		Body: tdlExportBody{
			Desc: tdlExportDesc{
				StaticVariables: tdlExportStaticVars{
					SVExportFormat:   "$$SysName:XML",
					SVCurrentCompany: strings.TrimSpace(companyName),
				},
				TDL: tdlWrapper{
					TDLMessage: tdlMessage{
						Collection: tdlCollection{
							Name:     "ImpMgrPendingBills",
							IsModify: "No",
							Type:     "Bills",
							ChildOf:  ledger,
							Fetch:    "Name, Parent, BillDate, ClosingBalance",
							Filter:   "ImpMgrBillLedgerFilter",
						},
						System: &tdlSystem{
							Type:    "Formulae",
							Name:    "ImpMgrBillLedgerFilter",
							Formula: formula,
						},
					},
				},
			},
		},
	})
	if err != nil {
		return nil, err
	}

	respBytes, err := c.postXML(ctx, reqXML, c.readTimeout)
	if err != nil {
		return nil, err
	}
	if err := checkTDLExportError(respBytes); err != nil {
		return nil, err
	}

	var parsed struct {
		Body struct {
			Data struct {
				Collection struct {
					Bills []struct {
						NameAttr       string `xml:"NAME,attr"`
						Name           string `xml:"NAME"`
						Parent         string `xml:"PARENT"`
						BillDate       string `xml:"BILLDATE"`
						ClosingBalance string `xml:"CLOSINGBALANCE"`
					} `xml:"BILL"`
				} `xml:"COLLECTION"`
			} `xml:"DATA"`
		} `xml:"BODY"`
	}
	if err := xml.Unmarshal(respBytes, &parsed); err != nil {
		return nil, fmt.Errorf("parse pending bills XML: %w", err)
	}

	bills := make([]TallyPendingBill, 0, len(parsed.Body.Data.Collection.Bills))
	for _, raw := range parsed.Body.Data.Collection.Bills {
		name := firstNonEmpty(raw.Name, raw.NameAttr)
		if name == "" {
			continue
		}
		bal, isDr := parseTallyAmount(raw.ClosingBalance)
		bills = append(bills, TallyPendingBill{
			Name:           name,
			LedgerName:     firstNonEmpty(raw.Parent, ledger),
			BillDate:       normalizeTallyDateBestEffort(raw.BillDate),
			ClosingBalance: bal,
			PendingRupees:  int64(math.Round(math.Abs(bal))),
			IsDebit:        isDr,
		})
	}
	return bills, nil
}

// FindExistingVoucher executes a filtered TDL Voucher collection query over [fyStart, fyEnd]
// matching either RemoteID or (VoucherTypeName + Reference/Amount). Never exports the full Day Book.
func (c *TallyClient) FindExistingVoucher(
	ctx context.Context,
	companyName, fyStart, fyEnd, voucherType, remoteID, refNo string,
	amountINR int64,
) (*TallyExistingVoucher, error) {
	return c.FindExistingVoucherWithNumber(ctx, companyName, fyStart, fyEnd, voucherType, remoteID, refNo, "", amountINR)
}

// FindExistingVoucherWithNumber executes a filtered TDL Voucher collection query over [fyStart, fyEnd]
// matching RemoteID, (VoucherTypeName + VoucherNumber), or (VoucherTypeName + Reference/Amount).
func (c *TallyClient) FindExistingVoucherWithNumber(
	ctx context.Context,
	companyName, fyStart, fyEnd, voucherType, remoteID, refNo, voucherNumber string,
	amountINR int64,
) (*TallyExistingVoucher, error) {
	fromDate, toDate, err := parseTallyFYRange(fyStart, fyEnd)
	if err != nil {
		return nil, err
	}

	remoteTrim := strings.TrimSpace(remoteID)
	vchTypeTrim := strings.TrimSpace(voucherType)
	refTrim := strings.TrimSpace(refNo)
	vchNumTrim := strings.TrimSpace(voucherNumber)

	var clauses []string
	if remoteTrim != "" {
		clauses = append(clauses, fmt.Sprintf(`($RemoteId = "%s")`, escapeTDLString(remoteTrim)))
	}
	if vchTypeTrim != "" && vchNumTrim != "" {
		clauses = append(clauses, fmt.Sprintf(`($VoucherTypeName = "%s" AND $VoucherNumber = "%s")`, escapeTDLString(vchTypeTrim), escapeTDLString(vchNumTrim)))
	}
	if vchTypeTrim != "" && refTrim != "" {
		clauses = append(clauses, fmt.Sprintf(`($VoucherTypeName = "%s" AND $Reference = "%s")`, escapeTDLString(vchTypeTrim), escapeTDLString(refTrim)))
	}
	if len(clauses) == 0 {
		return nil, fmt.Errorf("FindExistingVoucher requires remoteID or (voucherType and refNo)")
	}
	formula := strings.Join(clauses, " OR ")

	reqXML, err := marshalTDLExport(tdlExportEnvelope{
		Header: tdlExportHead{
			Version:      1,
			TallyRequest: "Export",
			Type:         "Collection",
			ID:           "ImpMgrExistingVouchers",
		},
		Body: tdlExportBody{
			Desc: tdlExportDesc{
				StaticVariables: tdlExportStaticVars{
					SVExportFormat:   "$$SysName:XML",
					SVCurrentCompany: strings.TrimSpace(companyName),
					SVFromDate:       fromDate,
					SVToDate:         toDate,
				},
				TDL: tdlWrapper{
					TDLMessage: tdlMessage{
						Collection: tdlCollection{
							Name:     "ImpMgrExistingVouchers",
							IsModify: "No",
							Type:     "Voucher",
							Fetch:    "MasterId, VoucherNumber, VoucherTypeName, Date, Reference, RemoteId, Amount",
							Filter:   "ImpMgrExistingVoucherFilter",
						},
						System: &tdlSystem{
							Type:    "Formulae",
							Name:    "ImpMgrExistingVoucherFilter",
							Formula: formula,
						},
					},
				},
			},
		},
	})
	if err != nil {
		return nil, err
	}

	respBytes, err := c.postXML(ctx, reqXML, c.readTimeout)
	if err != nil {
		return nil, err
	}
	if err := checkTDLExportError(respBytes); err != nil {
		return nil, err
	}

	var parsed struct {
		Body struct {
			Data struct {
				Collection struct {
					Vouchers []struct {
						RemoteIDAttr    string `xml:"REMOTEID,attr"`
						MasterID        string `xml:"MASTERID"`
						VoucherNumber   string `xml:"VOUCHERNUMBER"`
						VoucherTypeName string `xml:"VOUCHERTYPENAME"`
						Date            string `xml:"DATE"`
						Reference       string `xml:"REFERENCE"`
						RemoteID        string `xml:"REMOTEID"`
						Amount          string `xml:"AMOUNT"`
					} `xml:"VOUCHER"`
				} `xml:"COLLECTION"`
			} `xml:"DATA"`
		} `xml:"BODY"`
	}
	if err := xml.Unmarshal(respBytes, &parsed); err != nil {
		return nil, fmt.Errorf("parse existing vouchers XML: %w", err)
	}

	candidates := make([]TallyExistingVoucher, 0, len(parsed.Body.Data.Collection.Vouchers))
	for _, raw := range parsed.Body.Data.Collection.Vouchers {
		amtFloat, _ := parseTallyAmount(raw.Amount)
		candidates = append(candidates, TallyExistingVoucher{
			MasterID:      strings.TrimSpace(raw.MasterID),
			VoucherNumber: strings.TrimSpace(raw.VoucherNumber),
			VoucherType:   strings.TrimSpace(raw.VoucherTypeName),
			Date:          normalizeTallyDateBestEffort(raw.Date),
			Reference:     strings.TrimSpace(raw.Reference),
			RemoteID:      firstNonEmpty(raw.RemoteID, raw.RemoteIDAttr),
			AmountINR:     int64(math.Round(math.Abs(amtFloat))),
		})
	}

	// Primary match: exact RemoteID
	if remoteTrim != "" {
		for i := range candidates {
			if strings.EqualFold(candidates[i].RemoteID, remoteTrim) {
				candidates[i].MatchedBy = "REMOTEID"
				return &candidates[i], nil
			}
		}
	}

	// Explicit manual VoucherNumber match: (VoucherType, VoucherNumber)
	if vchTypeTrim != "" && vchNumTrim != "" {
		for i := range candidates {
			if strings.EqualFold(candidates[i].VoucherType, vchTypeTrim) &&
				strings.EqualFold(candidates[i].VoucherNumber, vchNumTrim) {
				candidates[i].MatchedBy = "VOUCHER_NUMBER"
				return &candidates[i], nil
			}
		}
	}

	// Secondary match: (VoucherType, Reference, AmountINR)
	if vchTypeTrim != "" && refTrim != "" {
		for i := range candidates {
			if strings.EqualFold(candidates[i].VoucherType, vchTypeTrim) &&
				strings.EqualFold(candidates[i].Reference, refTrim) &&
				(amountINR <= 0 || candidates[i].AmountINR == 0 || candidates[i].AmountINR == amountINR) {
				candidates[i].MatchedBy = "VOUCHER_FIELDS"
				return &candidates[i], nil
			}
		}
	}

	return nil, nil
}

// FetchJournalVouchersInFY executes a filtered TDL Voucher collection query over [fyStart, fyEnd]
// matching VoucherTypeName in voucherTypes, returning nested ALLLEDGERENTRIES.LIST and BILLALLOCATIONS.LIST
// entries for expense duplicate detection and Tally-to-Import-Manager matching. Never exports the full Day Book.
func (c *TallyClient) FetchJournalVouchersInFY(
	ctx context.Context,
	companyName, fyStart, fyEnd string,
	voucherTypes []string,
) ([]TallyJournalVoucherRecord, error) {
	fromDate, toDate, err := parseTallyFYRange(fyStart, fyEnd)
	if err != nil {
		return nil, err
	}

	seenTypes := make(map[string]struct{}, len(voucherTypes))
	clauses := make([]string, 0, len(voucherTypes))
	for _, rawVT := range voucherTypes {
		vt := strings.TrimSpace(rawVT)
		if vt == "" {
			continue
		}
		key := strings.ToLower(vt)
		if _, dup := seenTypes[key]; dup {
			continue
		}
		seenTypes[key] = struct{}{}
		clauses = append(clauses, fmt.Sprintf(`($VoucherTypeName = "%s")`, escapeTDLString(vt)))
	}
	if len(clauses) == 0 {
		return nil, fmt.Errorf("FetchJournalVouchersInFY requires at least one voucher type")
	}
	formula := strings.Join(clauses, " OR ")

	reqXML, err := marshalTDLExport(tdlExportEnvelope{
		Header: tdlExportHead{
			Version:      1,
			TallyRequest: "Export",
			Type:         "Collection",
			ID:           "ImpMgrJournalVouchers",
		},
		Body: tdlExportBody{
			Desc: tdlExportDesc{
				StaticVariables: tdlExportStaticVars{
					SVExportFormat:   "$$SysName:XML",
					SVCurrentCompany: strings.TrimSpace(companyName),
					SVFromDate:       fromDate,
					SVToDate:         toDate,
				},
				TDL: tdlWrapper{
					TDLMessage: tdlMessage{
						Collection: tdlCollection{
							Name:     "ImpMgrJournalVouchers",
							IsModify: "No",
							Type:     "Voucher",
							Fetch:    "MasterId, VoucherNumber, VoucherTypeName, Date, Reference, PartyLedgerName, RemoteId, Amount, AllLedgerEntries.LedgerName, AllLedgerEntries.Amount, AllLedgerEntries.BillAllocations.Name, AllLedgerEntries.BillAllocations.BillType, AllLedgerEntries.BillAllocations.Amount",
							Filter:   "ImpMgrJournalVoucherFilter",
						},
						System: &tdlSystem{
							Type:    "Formulae",
							Name:    "ImpMgrJournalVoucherFilter",
							Formula: formula,
						},
					},
				},
			},
		},
	})
	if err != nil {
		return nil, err
	}

	scanTimeout := c.readTimeout
	if scanTimeout >= defaultReadTimeout && scanTimeout < 30*time.Second {
		scanTimeout = 30 * time.Second
	}
	respBytes, err := c.postXML(ctx, reqXML, scanTimeout)
	if err != nil {
		return nil, err
	}
	if err := checkTDLExportError(respBytes); err != nil {
		return nil, err
	}

	type rawJournalBillAlloc struct {
		NameAttr string `xml:"NAME,attr"`
		Name     string `xml:"NAME"`
		BillType string `xml:"BILLTYPE"`
		Amount   string `xml:"AMOUNT"`
	}
	type rawJournalLedgerEntry struct {
		LedgerName      string                `xml:"LEDGERNAME"`
		Amount          string                `xml:"AMOUNT"`
		BillAllocations []rawJournalBillAlloc `xml:"BILLALLOCATIONS.LIST"`
	}
	var parsed struct {
		Body struct {
			Data struct {
				Collection struct {
					Vouchers []struct {
						RemoteIDAttr     string                  `xml:"REMOTEID,attr"`
						VchTypeAttr      string                  `xml:"VCHTYPE,attr"`
						MasterID         string                  `xml:"MASTERID"`
						VoucherNumber    string                  `xml:"VOUCHERNUMBER"`
						VoucherTypeName  string                  `xml:"VOUCHERTYPENAME"`
						Date             string                  `xml:"DATE"`
						Reference        string                  `xml:"REFERENCE"`
						PartyLedgerName  string                  `xml:"PARTYLEDGERNAME"`
						RemoteID         string                  `xml:"REMOTEID"`
						Amount           string                  `xml:"AMOUNT"`
						AllLedgerEntries []rawJournalLedgerEntry `xml:"ALLLEDGERENTRIES.LIST"`
						LedgerEntries    []rawJournalLedgerEntry `xml:"LEDGERENTRIES.LIST"`
					} `xml:"VOUCHER"`
				} `xml:"COLLECTION"`
			} `xml:"DATA"`
		} `xml:"BODY"`
	}
	if err := xml.Unmarshal(respBytes, &parsed); err != nil {
		return nil, fmt.Errorf("parse journal vouchers XML: %w", err)
	}

	records := make([]TallyJournalVoucherRecord, 0, len(parsed.Body.Data.Collection.Vouchers))
	for _, raw := range parsed.Body.Data.Collection.Vouchers {
		amtFloat, _ := parseTallyAmount(raw.Amount)
		rawEntries := raw.AllLedgerEntries
		if len(rawEntries) == 0 {
			rawEntries = raw.LedgerEntries
		}
		entries := make([]TallyJournalLedgerEntry, 0, len(rawEntries))
		for _, rawEntry := range rawEntries {
			ledgerName := strings.TrimSpace(rawEntry.LedgerName)
			if ledgerName == "" {
				continue
			}
			entryAmt, entryDr := parseTallyAmount(rawEntry.Amount)
			allocs := make([]TallyJournalBillAllocation, 0, len(rawEntry.BillAllocations))
			for _, rawAlloc := range rawEntry.BillAllocations {
				allocName := firstNonEmpty(rawAlloc.Name, rawAlloc.NameAttr)
				if allocName == "" {
					continue
				}
				allocAmt, allocDr := parseTallyAmount(rawAlloc.Amount)
				allocs = append(allocs, TallyJournalBillAllocation{
					Name:      allocName,
					BillType:  strings.TrimSpace(rawAlloc.BillType),
					Amount:    allocAmt,
					AmountINR: int64(math.Round(math.Abs(allocAmt))),
					IsDebit:   allocDr,
				})
			}
			entries = append(entries, TallyJournalLedgerEntry{
				LedgerName:      ledgerName,
				Amount:          entryAmt,
				AmountINR:       int64(math.Round(math.Abs(entryAmt))),
				IsDebit:         entryDr,
				BillAllocations: allocs,
			})
		}

		records = append(records, TallyJournalVoucherRecord{
			MasterID:        strings.TrimSpace(raw.MasterID),
			VoucherNumber:   strings.TrimSpace(raw.VoucherNumber),
			VoucherType:     firstNonEmpty(raw.VoucherTypeName, raw.VchTypeAttr),
			Date:            normalizeTallyDateBestEffort(raw.Date),
			Reference:       strings.TrimSpace(raw.Reference),
			PartyLedgerName: strings.TrimSpace(raw.PartyLedgerName),
			RemoteID:        firstNonEmpty(raw.RemoteID, raw.RemoteIDAttr),
			AmountINR:       int64(math.Round(math.Abs(amtFloat))),
			LedgerEntries:   entries,
		})
	}
	return records, nil
}

// SendCreateVoucher transmits a Create-only Import Data XML payload using writeTimeout and
// parses Tally's response into a TallyImportOutcome.
func (c *TallyClient) SendCreateVoucher(ctx context.Context, xmlBytes []byte) (TallyImportOutcome, error) {
	if len(bytes.TrimSpace(xmlBytes)) == 0 {
		return TallyImportOutcome{}, fmt.Errorf("voucher XML payload is empty")
	}
	respBytes, err := c.postXML(ctx, xmlBytes, c.writeTimeout)
	if err != nil {
		return TallyImportOutcome{}, err
	}
	return ParseImportResponse(respBytes)
}

func (c *TallyClient) postXML(ctx context.Context, payload []byte, timeout time.Duration) ([]byte, error) {
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, c.serverURL, bytes.NewReader(payload))
	if err != nil {
		return nil, fmt.Errorf("create Tally HTTP request: %w", err)
	}
	req.Header.Set("Content-Type", "application/xml; charset=utf-8")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, fmt.Errorf("read Tally HTTP response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("Tally HTTP status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return sanitizeTallyXML(body), nil
}

// checkTDLExportError detects HTTP 200 Tally export failures signaled via <LINEERROR> or
// <STATUS>0</STATUS> without collection data so callers never mistake an error for empty results.
func checkTDLExportError(respBytes []byte) error {
	trimmed := bytes.TrimSpace(respBytes)
	if len(trimmed) == 0 {
		return fmt.Errorf("empty Tally export response")
	}

	dec := xml.NewDecoder(bytes.NewReader(trimmed))
	var lineErrors []string
	var statusVal string
	var hasStatus bool
	var hasCollection bool

	for {
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return fmt.Errorf("invalid Tally export XML: %w", err)
		}
		start, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		switch strings.ToUpper(strings.TrimSpace(start.Name.Local)) {
		case "LINEERROR":
			if val, ok := readElementText(dec, start); ok && val != "" {
				lineErrors = append(lineErrors, val)
			}
		case "STATUS":
			if val, ok := readElementText(dec, start); ok {
				statusVal = val
				hasStatus = true
			}
		case "COLLECTION":
			hasCollection = true
		}
	}

	if len(lineErrors) > 0 {
		return fmt.Errorf("Tally export error: %s", strings.Join(lineErrors, "; "))
	}
	if hasStatus && statusVal == "0" && !hasCollection {
		return fmt.Errorf("Tally export failed with STATUS=0 and no collection data")
	}
	return nil
}

func marshalTDLExport(env tdlExportEnvelope) ([]byte, error) {
	out, err := xml.MarshalIndent(env, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal Tally TDL request: %w", err)
	}
	return append(out, '\n'), nil
}

func escapeTDLString(s string) string {
	s = strings.ReplaceAll(s, `"`, `""`)
	return s
}

func parseTallyBool(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "yes", "true", "1":
		return true
	default:
		return false
	}
}

func parseTallyFYRange(fyStart, fyEnd string) (fromDate, toDate string, err error) {
	fromDate, err = toTallyYYYYMMDD(fyStart)
	if err != nil {
		return "", "", fmt.Errorf("invalid FY start date %q: %w", fyStart, err)
	}
	toDate, err = toTallyYYYYMMDD(fyEnd)
	if err != nil {
		return "", "", fmt.Errorf("invalid FY end date %q: %w", fyEnd, err)
	}
	return fromDate, toDate, nil
}

func parseTallyAmount(raw string) (float64, bool) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0, false
	}
	if strings.HasPrefix(s, "(-)") {
		s = "-" + strings.TrimSpace(strings.TrimPrefix(s, "(-)"))
	}
	lower := strings.ToLower(s)
	isDr := false
	if strings.HasSuffix(lower, "dr") {
		isDr = true
		s = strings.TrimSpace(s[:len(s)-2])
	} else if strings.HasSuffix(lower, "cr") {
		isDr = false
		s = strings.TrimSpace(s[:len(s)-2])
	}
	s = strings.ReplaceAll(s, ",", "")
	s = strings.ReplaceAll(s, "₹", "")
	s = strings.TrimSpace(s)
	val, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0, false
	}
	if val < 0 {
		isDr = true
	}
	return val, isDr
}

func normalizeTallyDateBestEffort(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	if len(trimmed) == 8 {
		if t, err := time.Parse("20060102", trimmed); err == nil {
			return t.Format("2006-01-02")
		}
	}
	if norm, err := validation.NormalizeDate(trimmed); err == nil && norm != "" {
		return norm
	}
	return trimmed
}
