package agent

import (
	"context"

	"ai-deal-closer/internal/domain"
	"ai-deal-closer/internal/modules/catalog"
	"ai-deal-closer/internal/modules/conversations"
	"ai-deal-closer/internal/modules/deals"
)

// Agen hanya mengenal data lewat antarmuka di file ini, tanpa SQL. Hal yang
// bukan wewenangnya sengaja tidak ada di sini: memutuskan approval,
// mengonfirmasi pembayaran, dan mencatat pesanan marketplace. Pesanan hanya
// dibatalkan bila buyer memintanya sendiri (lihat cancelOrder).

type Deals interface {
	// Permintaan dan syaratnya.
	AddDemand(context.Context, domain.Demand) (int64, error)
	ChangeTerms(ctx context.Context, demandID int64, qty int, price domain.Rupiah, pay domain.PaymentMethod, c domain.Costs) error
	Demand(ctx context.Context, id int64) (domain.Demand, domain.Rupiah, domain.Mandate, error)
	ChatDemand(ctx context.Context, convID, skuID int64) (domain.Demand, error)
	NewDemands(context.Context) ([]domain.Demand, error)

	// Tawaran dan approval. Agen hanya bisa meminta approval.
	MakeOffer(ctx context.Context, demandID int64, transferFee domain.Rupiah) (domain.Offer, error)
	AskConfirm(ctx context.Context, demandID int64) error
	OpenOffer(ctx context.Context, demandID int64) (domain.Offer, error)
	AcceptOffer(ctx context.Context, demandID int64) (domain.Offer, error)
	OfferAccepted(ctx context.Context, demandID int64, price domain.Rupiah) (bool, error)
	FinalOfferMade(ctx context.Context, demandID int64) (bool, error)
	OfferedPrices(ctx context.Context, demandID int64) ([]domain.Rupiah, error)
	LeaveProducts(ctx context.Context, convID, keepSKU int64) error
	TermsApproved(ctx context.Context, demandID int64) (bool, error)
	RequestApproval(ctx context.Context, demandID int64, reason string) (int64, error)
	Approval(ctx context.Context, id int64) (deals.Approval, error)
	PendingApprovals(context.Context) ([]int64, error)

	// Stok. Mandat ditegakkan ledger di dalam transaksinya.
	Available(ctx context.Context, skuID int64) (int, error)
	Levels(context.Context) (map[int64]int, error)
	Position(ctx context.Context, skuID int64) (deals.Position, error)
	Restock(ctx context.Context, skuID int64) (deals.Restock, error)
	Allocate(ctx context.Context, skuID int64) ([]deals.Decision, error)
	AllocatePackage(ctx context.Context, demandID int64) (deals.Decision, error)
	Reserve(ctx context.Context, demandID int64) (deals.Promise, error)
	HeldOrder(ctx context.Context, d domain.Demand) (domain.Demand, error)
	Replace(ctx context.Context, demandID int64) (deals.Promise, error)
	CancelOrder(ctx context.Context, orderID int64) error
	HasDue(context.Context) (bool, error)
	ExpireDue(context.Context) ([]deals.Promise, error)

	// Tautan bayar.
	ActivePromise(ctx context.Context, demandID int64) (int64, error)
	PromiseDemand(ctx context.Context, promiseID int64) (domain.Demand, error)
	PromisesWithoutOrder(context.Context) ([]int64, error)
	CreateOrder(ctx context.Context, promiseID int64) (deals.Order, error)
	Invoice(ctx context.Context, token string) (deals.Invoice, error)
	Notices(context.Context) ([]deals.Notice, error)
	SetNoticed(ctx context.Context, orderID int64, state string) error
	DemandOrders(ctx context.Context, demandID int64) ([]int64, error)
	ChatOrders(ctx context.Context, convID int64, limit int) ([]deals.ChatOrder, error)
}

// Rates adalah biaya dan cara bayar yang diatur owner.
type Rates interface {
	Quote(ctx context.Context, channel string, pay domain.PaymentMethod, skuID int64, price domain.Rupiah) (domain.Costs, error)
	QuoteDemand(ctx context.Context, d domain.Demand, pay domain.PaymentMethod, price domain.Rupiah) (domain.Costs, error)
	Payments(ctx context.Context, channel string, k catalog.Kind) ([]domain.PaymentMethod, error)
	TransferFee(ctx context.Context, channel string) (domain.Rupiah, error)
}

type Catalog interface {
	Search(ctx context.Context, query string) (catalog.Found, error)
	Selling(context.Context) (int, error)
	Load(ctx context.Context, skuID int64) (catalog.SKU, error)
	Mappings(ctx context.Context, skuID int64) ([]catalog.Mapping, error)
	SetSynced(ctx context.Context, channel string, skuID int64, stock int) error
	Unsynced(ctx context.Context, stock map[int64]int) ([]int64, error)
}

type Chats interface {
	Open(ctx context.Context, skuID int64, channel, buyer string) (int64, error)
	Load(ctx context.Context, id int64) (conversations.Conversation, error)
	SetProduct(ctx context.Context, convID, skuID int64) error
	Said(ctx context.Context, convID int64, sender string) ([]string, error)
	LastSaid(ctx context.Context, convID int64, sender string) (string, error)
	LastFromStore(ctx context.Context, convID int64) (string, error)
	SendLink(ctx context.Context, convID, orderID int64, text string) error
	LinkSent(ctx context.Context, orderIDs []int64) (bool, error)
	Plan(ctx context.Context, convID int64) (string, error)
	SavePlan(ctx context.Context, convID int64, plan string) error

	AddMessage(ctx context.Context, convID int64, sender, text string) error
	AskOwner(ctx context.Context, convID int64, question string) error
	Question(ctx context.Context, convID int64) (string, error)
	StartRun(ctx context.Context, convID int64, said, model string, transcript func([]conversations.Message) (string, error)) (int64, error)
	LoadRun(ctx context.Context, id int64) (conversations.Run, error)
	SaveRun(context.Context, conversations.Run) error
	FinishRun(ctx context.Context, r conversations.Run, text string) error
	UnfinishedRuns(context.Context) ([]conversations.Run, error)
	WaitingRun(ctx context.Context, approvalID int64) (int64, error)

	StartApprovalTask(ctx context.Context, role string, approvalID int64) (id int64, ok bool, err error)
	StartRunTask(ctx context.Context, role string, runID int64) (int64, error)
	FinishTask(ctx context.Context, id int64, status, model, result, msg string) error
	FinishedTasks(ctx context.Context, approvalID int64) (int, error)
	AddTrace(context.Context, conversations.Trace) (int64, error)
	ToolSucceeded(ctx context.Context, convID int64, tool string) (bool, error)
}
