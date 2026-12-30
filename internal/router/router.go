package router

import (
	"fmt"
	"net/http"
	"net/http/pprof"
	"path/filepath"
	"strings"

	"github.com/omareloui/tyche/internal/brandicons"
	"github.com/omareloui/tyche/internal/handler"
	"github.com/omareloui/tyche/internal/middleware"
	"github.com/omareloui/tyche/internal/route_handler"
)

type Router interface {
	http.Handler
}

// auth, deleted and vault are the Auth, Deleted and Vault middlewares
// wrapping every route, set by New as they go through the handler
// (refreshing the tokens, signing out deleted accounts, unlocking the
// encrypted databases).
var auth, deleted, vault func(http.Handler) http.Handler

// badge counts the installed apps' badge again after the requests of a
// tenant with one (middleware.Badge), set by New.
var badge func(http.Handler) http.Handler

// upkeep runs a tenant's daily upkeep (the recurrent transactions'
// occurrences due, ...) before its requests, once a day
// (middleware.DailyUpkeep), set by New.
var upkeep func(http.Handler) http.Handler

func New(h *handler.Handler) Router {
	auth = middleware.Auth(h.RefreshSession)
	deleted = middleware.Deleted(h.IsTenantDeleted, handler.SignOutDeleted)
	vault = middleware.Vault(h.OpenVault)
	badge = middleware.Badge(h.RefreshBadge)
	upkeep = middleware.DailyUpkeep(h.DailyUpkeep)
	mux := http.NewServeMux()

	mux.Handle("GET /{$}", handlePub(h.HomePage))

	mux.Handle("GET /merchant-spending", handle(h.MerchantSpending))
	mux.Handle("GET /dashboard/budgets", handle(h.DashboardBudgets))
	mux.Handle("GET /dashboard/safe-to-spend", handle(h.DashboardSafeToSpend))
	mux.Handle("GET /dashboard/categories", handle(h.DashboardCategories))
	mux.Handle("GET /dashboard/goals", handle(h.DashboardGoals))
	mux.Handle("GET /dashboard/shipments", handle(h.DashboardShipments))
	mux.Handle("GET /dashboard/net-worth", handle(h.DashboardNetWorth))
	mux.Handle("GET /dashboard/budget-pace", handle(h.DashboardBudgetPace))
	mux.Handle("GET /dashboard/glance", handle(h.DashboardGlance))
	mux.Handle("GET /dashboard/activity", handle(h.DashboardActivity))
	mux.Handle("GET /dashboard/accounts", handle(h.DashboardAccounts))
	mux.Handle("GET /dashboard/heatmap", handle(h.DashboardHeatmap))
	mux.Handle("GET /recap", handle(h.MonthRecap))

	mux.Handle("GET /health", handlePubJSON(h.Health))

	mux.Handle("GET /accounts", handle(h.Accounts))
	mux.Handle("GET /accounts/summary", handle(h.AccountsSummary))
	mux.Handle("GET /accounts/summary/gains", handle(h.AccountsSummaryGains))
	mux.Handle("POST /accounts", handle(h.CreateAccount))
	mux.Handle("POST /accounts/delete", handle(h.DeleteAccounts, middleware.HTMXOnly))
	mux.Handle("POST /accounts/bulk-edit", handle(h.BulkEditAccounts, middleware.HTMXOnly))
	mux.Handle("GET /accounts/fix-balances", handle(h.GetFixBalances))
	mux.Handle("POST /accounts/fix-balances", handle(h.FixBalances))
	mux.Handle("GET /accounts/{id}", handle(h.LiveAccount(h.Account)))
	mux.Handle("GET /accounts/{id}/details", handle(h.LiveAccount(h.AccountDetails)))
	mux.Handle("GET /accounts/{id}/history", handle(h.LiveAccount(h.AccountHistory)))
	mux.Handle("GET /accounts/{id}/gain", handle(h.LiveAccount(h.AccountGain)))
	mux.Handle("PUT /accounts/{id}/note", handle(h.LiveAccount(h.SetAccountNote)))
	mux.Handle("GET /accounts/{id}/edit", handle(h.LiveAccount(h.GetEditAccount)))
	mux.Handle("PUT /accounts/{id}", handle(h.LiveAccount(h.EditAccount)))
	mux.Handle("PUT /accounts/{id}/default", handle(h.LiveAccount(h.SetDefaultAccount)))
	mux.Handle("PUT /accounts/{id}/archive", handle(h.LiveAccount(h.ToggleArchiveAccount)))
	mux.Handle("GET /accounts/{id}/adjust", handle(h.LiveAccount(h.GetAdjustBalance)))
	mux.Handle("POST /accounts/{id}/adjust", handle(h.LiveAccount(h.AdjustBalance)))
	mux.Handle("GET /accounts/{id}/delete-form", handle(h.LiveAccount(h.GetAccountDeleteForm)))
	mux.Handle("POST /accounts/{id}/delete-inputs", handle(h.LiveAccount(h.AccountDeleteInputs)))
	mux.Handle("DELETE /accounts/{id}", handle(h.LiveAccount(h.DeleteAccount)))
	// With the delete drawer's form (htmx sends a DELETE's in its body, unparsed).
	mux.Handle("POST /accounts/{id}/delete", handle(h.LiveAccount(h.DeleteAccount)))

	mux.Handle("GET /categories", handle(h.Categories))
	mux.Handle("POST /categories/delete", handle(h.DeleteCategories, middleware.HTMXOnly))
	mux.Handle("POST /categories", handle(h.CreateCategory))
	mux.Handle("POST /categories/quick", handle(h.QuickCreateCategory))
	mux.Handle("GET /categories/budget", handle(h.CategoriesBudget))
	mux.Handle("GET /categories/{id}", handle(h.Category))
	mux.Handle("GET /categories/{id}/details", handle(h.CategoryDetails))
	mux.Handle("GET /categories/{id}/days", handle(h.CategoryDays))
	mux.Handle("GET /categories/{id}/edit", handle(h.GetEditCategory))
	mux.Handle("PUT /categories/{id}", handle(h.EditCategory))
	mux.Handle("DELETE /categories/{id}", handle(h.DeleteCategory))

	mux.Handle("GET /transactions", handle(h.Transactions))
	mux.Handle("POST /transactions", handle(h.CreateTransaction))
	mux.Handle("GET /transactions/more", handle(h.TransactionsMore))
	mux.Handle("GET /transactions/list", handle(h.TransactionsLoadedList))
	mux.Handle("GET /transactions/{id}", handle(h.CancelTxPicker))
	mux.Handle("GET /transactions/{id}/details", handle(h.TransactionDetails))
	mux.Handle("GET /transactions/{id}/edit", handle(h.GetEditTransaction))
	mux.Handle("PUT /transactions/{id}", handle(h.EditTransaction))
	mux.Handle("PUT /transactions/{id}/fulfill", handle(h.FulfillTransaction))
	mux.Handle("PUT /transactions/{id}/reviewed", handle(h.MarkTransactionReviewed))
	mux.Handle("PUT /transactions/{id}/note", handle(h.SetTransactionNote))
	mux.Handle("PUT /transactions/{id}/description", handle(h.SetTransactionDescription, middleware.HTMXOnly))
	mux.Handle("GET /transactions/{id}/pick/{field}", handle(h.TxPicker))
	mux.Handle("PUT /transactions/{id}/pick/{field}", handle(h.SetTxPick, middleware.HTMXOnly))
	mux.Handle("DELETE /transactions/{id}/merchant-guess", handle(h.RejectTxMerchantGuess, middleware.HTMXOnly))
	mux.Handle("PUT /transactions/{id}/tags", handle(h.SetTxTags, middleware.HTMXOnly))
	mux.Handle("DELETE /transactions/{id}/reviewed", handle(h.MarkTransactionNeedsReview))
	mux.Handle("PUT /transactions/reviewed", handle(h.MarkAllTransactionsReviewed))
	mux.Handle("GET /transactions/{id}/category", handle(h.GetReviewCategoryPicker))
	mux.Handle("PUT /transactions/{id}/category", handle(h.ReviewTransactionCategory))
	mux.Handle("GET /transactions/{id}/duplicate", handle(h.DuplicateTransaction))
	mux.Handle("DELETE /transactions/{id}", handle(h.DeleteTransaction))
	mux.Handle("POST /transactions/delete", handle(h.DeleteTransactions))
	mux.Handle("POST /transactions/bulk-edit/form", handle(h.BulkEditTransactionsForm))
	mux.Handle("POST /transactions/bulk-edit", handle(h.BulkEditTransactions))
	mux.Handle("POST /transactions/bulk-edit/pick/{field}", handle(h.BulkEditPicker))
	mux.Handle("POST /transactions/bulk-edit/tag-option", handle(h.BulkTagOption))
	mux.Handle("POST /transactions/quick", handle(h.QuickAdd, middleware.HTMXOnly))
	mux.Handle("GET /transactions/{id}/reimburses", handle(h.GetReimbursePicker))
	mux.Handle("PUT /transactions/{id}/reimburses", handle(h.LinkReimbursement))
	mux.Handle("DELETE /transactions/{id}/reimburses", handle(h.UnlinkReimbursement))
	mux.Handle("GET /transactions/{id}/payback-match", handle(h.GetPaybackMatchPicker))
	mux.Handle("PUT /transactions/{id}/payback-match", handle(h.MatchPayment))
	mux.Handle("GET /transactions/{id}/bought-by", handle(h.GetBoughtByPicker))
	mux.Handle("PUT /transactions/{id}/bought-by", handle(h.LinkBoughtBy))
	mux.Handle("GET /transactions/{id}/bought-for", handle(h.GetBoughtForPicker))
	mux.Handle("PUT /transactions/{id}/bought-for", handle(h.LinkBoughtFor))
	mux.Handle("DELETE /transactions/{id}/bought-for", handle(h.UnlinkBoughtFor))
	mux.Handle("POST /transactions/bought-by/person", handle(h.QuickCreateBoughtByPerson))
	mux.Handle("GET /transactions/{id}/for-others", handle(h.GetTxForOthersPicker))
	mux.Handle("PUT /transactions/{id}/for-others", handle(h.SetTxForOthers, middleware.HTMXOnly))
	mux.Handle("GET /transactions/{id}/transfer-pair", handle(h.GetTransferPairPicker))
	mux.Handle("PUT /transactions/{id}/transfer-pair", handle(h.LinkTransferPair))
	mux.Handle("DELETE /transactions/{id}/transfer-pair", handle(h.UnlinkTransferPair))
	mux.Handle("GET /transactions/{id}/recurrent-match", handle(h.GetRecurrentMatchPicker))
	mux.Handle("GET /transactions/{id}/merge", handle(h.GetImportMergePicker))
	mux.Handle("GET /transactions/{id}/import-row", handle(h.GetTxImportRow))
	mux.Handle("PUT /transactions/{id}/merge", handle(h.MergeImported, middleware.HTMXOnly))
	mux.Handle("PUT /transactions/{id}/recurrent-match", handle(h.MatchRecurrentOccurrence))
	mux.Handle("POST /receipts/scan/{id}", handle(h.ScanReceiptIntoForm, middleware.HTMXOnly))
	mux.Handle("POST /receipts/estimate/{id}", handle(h.EstimateItemsAmount, middleware.HTMXOnly))
	mux.Handle("POST /transactions/{id}/receipt", handle(h.ScanReceiptIntoTx, middleware.HTMXOnly))
	// An image shared to the installed app: a new transaction or one there.
	mux.Handle("POST /receipts/shared", handle(h.SharedReceipt, middleware.HTMXOnly))
	mux.Handle("GET /receipts/shared/{id}/candidates", handle(h.SharedReceiptCandidates, middleware.HTMXOnly))
	mux.Handle("PUT /transactions/{id}/receipt", handle(h.AttachReceiptToTx, middleware.HTMXOnly))
	mux.Handle("POST /transactions/{id}/items", handle(h.AddTxItem))
	mux.Handle("DELETE /transactions/{id}/items/{itemID}", handle(h.DeleteTxItem))
	mux.Handle("PUT /transactions/{id}/items/{itemID}", handle(h.UpdateTxItem, middleware.HTMXOnly))
	mux.Handle("PUT /transactions/{id}/items/{itemID}/warranty", handle(h.SetTxItemWarranty, middleware.HTMXOnly))
	mux.Handle("PUT /transactions/{id}/items/{itemID}/move-back", handle(h.MoveSubLineBack, middleware.HTMXOnly))
	mux.Handle("GET /transactions/{id}/separate", handle(h.GetSubMove))
	mux.Handle("POST /transactions/{id}/separate", handle(h.CreateSub, middleware.HTMXOnly))
	mux.Handle("POST /transactions/{id}/separate/preview", handle(h.PreviewSubMove, middleware.HTMXOnly))
	mux.Handle("PUT /transactions/{id}/windows", handle(h.SetTransactionWindows, middleware.HTMXOnly))
	mux.Handle("PUT /transactions/{id}/historical", handle(h.SetTransactionHistorical, middleware.HTMXOnly))
	mux.Handle("GET /transactions/{id}/wishes", handle(h.GetTxWishes))
	mux.Handle("PUT /transactions/{id}/wishes", handle(h.AddTxWish, middleware.HTMXOnly))
	mux.Handle("DELETE /transactions/{id}/wishes/{wishID}", handle(h.DeleteTxWish, middleware.HTMXOnly))
	mux.Handle("GET /transactions/{id}/shipments", handle(h.GetTxShipments))
	mux.Handle("POST /transactions/{id}/shipments", handle(h.CreateTxShipment, middleware.HTMXOnly))
	mux.Handle("PUT /transactions/{id}/shipments", handle(h.AddTxShipment, middleware.HTMXOnly))
	mux.Handle("DELETE /transactions/{id}/shipments/{shipmentID}", handle(h.DeleteTxShipment, middleware.HTMXOnly))
	mux.Handle("GET /transactions/{id}/split", handle(h.GetTxSplit))
	mux.Handle("PUT /transactions/{id}/split", handle(h.SaveTxSplit, middleware.HTMXOnly))
	mux.Handle("POST /transactions/{id}/split/request", handle(h.RequestTxSplitPayments, middleware.HTMXOnly))
	mux.Handle("GET /receipts/{id}", handle(h.Receipt))
	mux.Handle("DELETE /receipts/{id}", handle(h.DeleteReceipt, middleware.HTMXOnly))

	mux.Handle("POST /recurrence-form/", handle(h.RecurrenceForm))
	mux.Handle("POST /recurrence-form/{id}", handle(h.RecurrenceForm))

	mux.Handle("GET /recurrent-tx", handle(h.RecurrentTxs))
	mux.Handle("POST /recurrent-tx", handle(h.CreateRecurrentTx))
	mux.Handle("POST /recurrent-tx/delete", handle(h.DeleteRecurrentTxs, middleware.HTMXOnly))
	mux.Handle("POST /recurrent-tx/bulk-edit", handle(h.BulkEditRecurrentTxs, middleware.HTMXOnly))
	mux.Handle("POST /recurrent-tx/bulk-edit/pick/{field}", handle(h.RecurrentTxsBulkPicker, middleware.HTMXOnly))
	mux.Handle("GET /recurrent-tx/suggestions", handle(h.SubscriptionSuggestions))
	mux.Handle("GET /recurrent-tx/suggestions/{cp}/{cur}/form", handle(h.SubscriptionForm))
	mux.Handle("POST /recurrent-tx/suggestions/{cp}/{cur}/dismiss", handle(h.DismissSubscription, middleware.HTMXOnly))
	mux.Handle("GET /recurrent-tx/{id}", handle(h.RecurrentTx))
	mux.Handle("GET /recurrent-tx/{id}/details", handle(h.RecurrentTxDetails))
	mux.Handle("PUT /recurrent-tx/{id}/note", handle(h.SetRecurrentTxNote))
	mux.Handle("GET /recurrent-tx/{id}/pick/{field}", handle(h.RecurrentTxPicker))
	mux.Handle("PUT /recurrent-tx/{id}/pick/{field}", handle(h.SetRecurrentTxPick, middleware.HTMXOnly))
	mux.Handle("GET /recurrent-tx/{id}/edit", handle(h.GetEditRecurrentTx))
	mux.Handle("PUT /recurrent-tx/{id}", handle(h.EditRecurrentTx))
	mux.Handle("PUT /recurrent-tx/{id}/pause", handle(h.PauseRecurrentTx))
	mux.Handle("DELETE /recurrent-tx/{id}/occurrences/{txID}", handle(h.SkipRecurrentOccurrence))
	mux.Handle("PUT /recurrent-tx/{id}/resume", handle(h.ResumeRecurrentTx))
	mux.Handle("DELETE /recurrent-tx/{id}", handle(h.DeleteRecurrentTx))
	mux.Handle("POST /recurrent-tx/{id}/items", handle(h.AddRecurrentTxItem))
	mux.Handle("DELETE /recurrent-tx/{id}/items/{itemID}", handle(h.DeleteRecurrentTxItem))
	mux.Handle("PUT /recurrent-tx/{id}/items/{itemID}", handle(h.UpdateRecurrentTxItem, middleware.HTMXOnly))

	mux.Handle("GET /goals", handle(h.Goals))
	mux.Handle("POST /goals/delete", handle(h.DeleteGoals, middleware.HTMXOnly))
	mux.Handle("POST /goals", handle(h.CreateGoal))
	mux.Handle("GET /goals/{id}", handle(h.Goal))
	mux.Handle("GET /goals/{id}/details", handle(h.GoalDetails))
	mux.Handle("GET /goals/{id}/gains", handle(h.GoalGains))
	mux.Handle("GET /goals/{id}/edit", handle(h.GetEditGoal))
	mux.Handle("GET /goals/{id}/money-form", handle(h.GetGoalMoneyForm))
	mux.Handle("POST /goals/{id}/money", handle(h.MoveGoalMoney))
	mux.Handle("POST /goals/{id}/money-inputs", handle(h.GoalMoneyInputs))
	mux.Handle("PUT /goals/{id}", handle(h.EditGoal))
	mux.Handle("GET /goals/{id}/fulfill-form", handle(h.GetGoalFulfillForm))
	mux.Handle("PUT /goals/{id}/fulfill", handle(h.FulfillGoal))
	mux.Handle("GET /goals/{id}/delete-form", handle(h.GetGoalDeleteForm))
	mux.Handle("POST /goals/{id}/delete", handle(h.DeleteGoal))
	mux.Handle("PUT /goals/{id}/unfulfill", handle(h.UnfulfillGoal))
	mux.Handle("GET /goals/{id}/plan", handle(h.GetGoalPlanForm))
	mux.Handle("POST /goals/{id}/plan/preview", handle(h.GoalPlanPreview))
	mux.Handle("PUT /goals/{id}/plan", handle(h.SetGoalPlan))
	mux.Handle("DELETE /goals/{id}/plan", handle(h.DeleteGoalPlan))
	mux.Handle("DELETE /goals/{id}", handle(h.DeleteGoal))

	// The wishlist moved to the goals page.
	mux.Handle("GET /decide", http.RedirectHandler("/goals?tab=wishlist", http.StatusFound))
	mux.Handle("GET /decide/afford", handle(h.AffordDrawer))
	mux.Handle("POST /decide/afford", handle(h.Afford))
	mux.Handle("POST /decide/goal", handle(h.SaveAffordGoal))
	mux.Handle("POST /decide/plan-preview", handle(h.PlanPreview))

	mux.Handle("POST /wishlist", handle(h.CreateWishlistItem))
	mux.Handle("GET /wishlist/{id}/details", handle(h.WishlistItemDetails))
	mux.Handle("PUT /wishlist/{id}/note", handle(h.SetWishlistItemNote))
	mux.Handle("GET /wishlist/{id}/edit", handle(h.GetEditWishlistItem))
	mux.Handle("PUT /wishlist/{id}", handle(h.EditWishlistItem))
	mux.Handle("PUT /wishlist/{id}/abandon", handle(h.AbandonWishlistItem))
	mux.Handle("PUT /wishlist/{id}/restore", handle(h.RestoreWishlistItem))
	mux.Handle("GET /wishlist/{id}/buy", handle(h.BuyWishlistItem))
	mux.Handle("GET /wishlist/{id}/bought", handle(h.GetWishBought))
	mux.Handle("PUT /wishlist/{id}/bought", handle(h.SetWishBought, middleware.HTMXOnly))
	mux.Handle("GET /wishlist/{id}/goal", handle(h.GetWishGoal))
	mux.Handle("POST /wishlist/{id}/goal", handle(h.SaveWishForGoal))
	mux.Handle("GET /wishlist/{id}/hold", handle(h.GetWishHold))
	mux.Handle("PUT /wishlist/{id}/hold", handle(h.SetWishHold))
	mux.Handle("DELETE /wishlist/{id}/hold", handle(h.ClearWishHold))
	mux.Handle("DELETE /wishlist/{id}", handle(h.DeleteWishlistItem))

	mux.Handle("GET /tags", handle(h.Tags))
	mux.Handle("POST /tags", handle(h.CreateTag))
	mux.Handle("GET /tags/list", handle(h.TagsList))
	mux.Handle("POST /tags/delete", handle(h.DeleteTags, middleware.HTMXOnly))
	mux.Handle("POST /tags/bulk-edit", handle(h.BulkEditTags, middleware.HTMXOnly))
	mux.Handle("GET /tags/{id}/details", handle(h.TagDetails))
	mux.Handle("GET /tags/{id}/days", handle(h.TagDays))
	mux.Handle("GET /tags/{id}/edit", handle(h.GetEditTag))
	mux.Handle("PUT /tags/{id}", handle(h.EditTag, middleware.HTMXOnly))
	mux.Handle("PUT /tags/{id}/archive", handle(h.ArchiveTag, middleware.HTMXOnly))
	mux.Handle("DELETE /tags/{id}", handle(h.DeleteTag, middleware.HTMXOnly))
	mux.Handle("GET /tags/{id}/range", handle(h.TagRange))
	mux.Handle("POST /tags/{id}/range", handle(h.ApplyTagRange, middleware.HTMXOnly))

	mux.Handle("GET /shipments", handle(h.Shipments))
	mux.Handle("POST /shipments", handle(h.CreateShipment))
	mux.Handle("GET /shipments/list", handle(h.ShipmentsList))
	mux.Handle("POST /shipments/delete", handle(h.DeleteShipments, middleware.HTMXOnly))
	mux.Handle("POST /shipments/bulk-edit", handle(h.BulkEditShipments, middleware.HTMXOnly))
	mux.Handle("GET /shipments/{id}/details", handle(h.ShipmentDetails))
	mux.Handle("GET /shipments/{id}/edit", handle(h.GetEditShipment))
	mux.Handle("PUT /shipments/{id}", handle(h.EditShipment, middleware.HTMXOnly))
	mux.Handle("POST /shipments/{id}/refresh", handle(h.RefreshShipment, middleware.HTMXOnly))
	mux.Handle("PUT /shipments/{id}/archive", handle(h.ArchiveShipment, middleware.HTMXOnly))
	mux.Handle("DELETE /shipments/{id}", handle(h.DeleteShipment, middleware.HTMXOnly))
	mux.Handle("GET /shipments/{id}/transaction", handle(h.GetShipmentTx))
	mux.Handle("PUT /shipments/{id}/transaction", handle(h.SetShipmentTx, middleware.HTMXOnly))
	mux.Handle("DELETE /shipments/{id}/transaction", handle(h.DeleteShipmentTx, middleware.HTMXOnly))

	mux.Handle("GET /counterparties", handle(h.Counterparties))
	mux.Handle("POST /counterparties/delete", handle(h.DeleteCounterparties, middleware.HTMXOnly))
	mux.Handle("POST /counterparties/bulk-edit", handle(h.BulkEditCounterparties, middleware.HTMXOnly))
	mux.Handle("POST /counterparties/bulk-edit/pick/{field}", handle(h.CounterpartiesBulkPicker, middleware.HTMXOnly))
	mux.Handle("POST /counterparties/bulk-edit/label-option", handle(h.CounterpartyBulkLabelOption, middleware.HTMXOnly))
	mux.Handle("POST /counterparties", handle(h.CreateCounterparty))
	mux.Handle("POST /counterparties/quick", handle(h.QuickCreateCounterparty))
	mux.Handle("GET /counterparties/summary", handle(h.CounterpartiesSummary))
	mux.Handle("GET /counterparties/map", handle(h.MerchantsMap))
	mux.Handle("GET /counterparties/{id}", handle(h.Counterparty))
	mux.Handle("GET /counterparties/{id}/details", handle(h.CounterpartyDetails))
	mux.Handle("GET /counterparties/{id}/map", handle(h.CounterpartyMap, middleware.HTMXOnly))
	mux.Handle("PUT /counterparties/{id}/locations/{loc}/coords", handle(h.PlaceCounterpartyLocation, middleware.HTMXOnly))
	mux.Handle("POST /counterparties/{id}/owed/settle", handle(h.SettlePersonOwed, middleware.HTMXOnly))
	mux.Handle("PUT /counterparties/{id}/note", handle(h.SetCounterpartyNote))
	mux.Handle("GET /counterparties/{id}/pick/category", handle(h.CounterpartyCategoryPicker))
	mux.Handle("PUT /counterparties/{id}/pick/category", handle(h.SetCounterpartyCategoryPick, middleware.HTMXOnly))
	mux.Handle("PUT /counterparties/{id}/archive", handle(h.ToggleArchiveCounterparty))
	mux.Handle("PUT /counterparties/{id}/rating", handle(h.RateCounterparty))
	mux.Handle("POST /counterparties/{id}/icon/detect", handle(h.RedetectCounterpartyIcon, middleware.HTMXOnly))
	mux.Handle("PUT /counterparties/{id}/price-level", handle(h.SetCounterpartyPriceLevel))
	mux.Handle("POST /counterparties/{id}/locations", handle(h.AddCounterpartyLocation))
	mux.Handle("PUT /counterparties/{id}/locations/{loc}", handle(h.UpdateCounterpartyLocation))
	mux.Handle("DELETE /counterparties/{id}/locations/{loc}", handle(h.DeleteCounterpartyLocation))
	mux.Handle("PUT /counterparties/{id}/labels", handle(h.SetCounterpartyLabels))
	mux.Handle("PUT /counterparties/{id}/name", handle(h.SetCounterpartyName, middleware.HTMXOnly))
	mux.Handle("PUT /counterparties/{id}/merchant", handle(h.SetCounterpartyMerchant, middleware.HTMXOnly))
	mux.Handle("PUT /counterparties/{id}/return-days", handle(h.SetCounterpartyReturnDays, middleware.HTMXOnly))
	mux.Handle("PUT /counterparties/{id}/icon", handle(h.SetCounterpartyIcon, middleware.HTMXOnly))
	mux.Handle("PUT /counterparties/{id}/aliases", handle(h.SetCounterpartyAlias, middleware.HTMXOnly))
	mux.Handle("GET /counterparties/{id}/merge", handle(h.GetMergeCounterparty))
	mux.Handle("POST /counterparties/{id}/merge", handle(h.MergeCounterparty))
	mux.Handle("DELETE /counterparties/{id}", handle(h.DeleteCounterparty))

	mux.Handle("GET /tools", handle(h.Tools))
	mux.Handle("GET /tools/cost-of-living", handle(h.CostOfLiving))
	mux.Handle("GET /tools/cost-of-living/result", handle(h.CostOfLivingResult, middleware.HTMXOnly))
	mux.Handle("POST /tools/cost-of-living/city", handle(h.EstimateCostOfLivingCity, middleware.HTMXOnly))
	mux.Handle("PUT /tools/cost-of-living/categories/{id}", handle(h.SetColCategoryGroup, middleware.HTMXOnly))
	mux.Handle("GET /tools/trips", handle(h.TripPlans))
	mux.Handle("POST /tools/trips", handle(h.CreateTripPlan, middleware.HTMXOnly))
	mux.Handle("GET /tools/trips/{id}", handle(h.TripPlanPage))
	mux.Handle("GET /tools/trips/{id}/edit", handle(h.GetEditTripPlan, middleware.HTMXOnly))
	mux.Handle("PUT /tools/trips/{id}", handle(h.EditTripPlan, middleware.HTMXOnly))
	mux.Handle("DELETE /tools/trips/{id}", handle(h.DeleteTripPlan, middleware.HTMXOnly))
	mux.Handle("POST /tools/trips/{id}/duplicate", handle(h.DuplicateTripPlan, middleware.HTMXOnly))
	mux.Handle("POST /tools/trips/{id}/estimate", handle(h.EstimateTripPlan, middleware.HTMXOnly))
	mux.Handle("GET /tools/trips/{id}/stops/new", handle(h.GetNewTripStop, middleware.HTMXOnly))
	mux.Handle("POST /tools/trips/{id}/stops", handle(h.SaveTripStop, middleware.HTMXOnly))
	mux.Handle("GET /tools/trips/{id}/stops/{sid}/edit", handle(h.GetEditTripStop, middleware.HTMXOnly))
	mux.Handle("PUT /tools/trips/{id}/stops/{sid}", handle(h.SaveTripStop, middleware.HTMXOnly))
	mux.Handle("DELETE /tools/trips/{id}/stops/{sid}", handle(h.DeleteTripStop, middleware.HTMXOnly))
	mux.Handle("POST /tools/trips/{id}/stops/{sid}/move", handle(h.MoveTripStop, middleware.HTMXOnly))
	mux.Handle("GET /tools/trips/{id}/lines/new", handle(h.GetNewTripLine, middleware.HTMXOnly))
	mux.Handle("POST /tools/trips/{id}/lines", handle(h.SaveTripLine, middleware.HTMXOnly))
	mux.Handle("GET /tools/trips/{id}/lines/{lid}/edit", handle(h.GetEditTripLine, middleware.HTMXOnly))
	mux.Handle("PUT /tools/trips/{id}/lines/{lid}", handle(h.SaveTripLine, middleware.HTMXOnly))
	mux.Handle("DELETE /tools/trips/{id}/lines/{lid}", handle(h.DeleteTripLine, middleware.HTMXOnly))
	mux.Handle("POST /tools/trips/{id}/lines/{lid}/reset", handle(h.ResetTripLine, middleware.HTMXOnly))
	mux.Handle("POST /tools/trips/{id}/tag", handle(h.CreateTripTag, middleware.HTMXOnly))
	mux.Handle("PUT /tools/trips/{id}/tag", handle(h.LinkTripTag, middleware.HTMXOnly))
	mux.Handle("PUT /tools/trips/{id}/tag/budget", handle(h.SetTripTagBudget, middleware.HTMXOnly))
	mux.Handle("POST /tools/trips/{id}/goal", handle(h.CreateTripGoal, middleware.HTMXOnly))
	mux.Handle("GET /tools/inflation", handle(h.InflationCalc))
	mux.Handle("GET /tools/inflation/result", handle(h.InflationCalcResult, middleware.HTMXOnly))
	mux.Handle("GET /tools/loan", handle(h.LoanTool))
	mux.Handle("GET /tools/loan/result", handle(h.LoanToolResult, middleware.HTMXOnly))
	mux.Handle("GET /tools/car", handle(h.CarTool))
	mux.Handle("GET /tools/car/result", handle(h.CarToolResult, middleware.HTMXOnly))
	mux.Handle("GET /tools/car/how", handle(h.CarToolHow, middleware.HTMXOnly))
	mux.Handle("GET /tools/rent-vs-buy", handle(h.RentBuyTool))
	mux.Handle("GET /tools/rent-vs-buy/result", handle(h.RentBuyResult, middleware.HTMXOnly))
	mux.Handle("GET /tools/rent-vs-buy/how", handle(h.RentBuyHow, middleware.HTMXOnly))
	mux.Handle("GET /tools/rent-vs-buy/goal", handle(h.GetRentBuyGoal, middleware.HTMXOnly))
	mux.Handle("POST /tools/rent-vs-buy/goal", handle(h.CreateRentBuyGoal, middleware.HTMXOnly))
	mux.Handle("POST /tools/market/fetch", handle(h.FetchMarket, middleware.HTMXOnly))
	mux.Handle("GET /tools/fire", handle(h.FireCalc))
	mux.Handle("GET /tools/fire/result", handle(h.FireCalcResult, middleware.HTMXOnly))
	mux.Handle("GET /tools/zakat", handle(h.ZakatCalc))
	mux.Handle("PUT /tools/zakat", handle(h.SaveZakat, middleware.HTMXOnly))
	mux.Handle("POST /tools/zakat/category", handle(h.CreateZakatCategory, middleware.HTMXOnly))
	mux.Handle("POST /tools/zakat/years", handle(h.LockZakatYear, middleware.HTMXOnly))
	mux.Handle("DELETE /tools/zakat/years/{id}", handle(h.DeleteZakatYear, middleware.HTMXOnly))
	mux.Handle("POST /tools/zakat/pay", handle(h.PayZakat, middleware.HTMXOnly))
	mux.Handle("GET /tools/salary", handle(h.SalaryCalc))
	mux.Handle("GET /tools/salary/body", handle(h.SalaryCalcBody, middleware.HTMXOnly))
	mux.Handle("GET /tools/salary/result", handle(h.SalaryCalcResult, middleware.HTMXOnly))
	mux.Handle("PUT /tools/salary/save-net", handle(h.SaveSalaryNet, middleware.HTMXOnly))
	mux.Handle("POST /tools/salary/rules/fetch", handle(h.FetchSalaryRules, middleware.HTMXOnly))
	mux.Handle("GET /tools/salary/rules", handle(h.SalaryRules, middleware.HTMXOnly))
	mux.Handle("GET /tools/salary/rules/new", handle(h.NewSalaryRule, middleware.HTMXOnly))
	mux.Handle("POST /tools/salary/rules", handle(h.CreateSalaryRule, middleware.HTMXOnly))
	mux.Handle("GET /tools/salary/rules/{id}/edit", handle(h.EditSalaryRule, middleware.HTMXOnly))
	mux.Handle("PUT /tools/salary/rules/{id}", handle(h.UpdateSalaryRule, middleware.HTMXOnly))
	mux.Handle("DELETE /tools/salary/rules/{id}", handle(h.DeleteSalaryRule, middleware.HTMXOnly))
	mux.Handle("GET /tools/salary/compare", handle(h.SalaryCompare))
	mux.Handle("GET /tools/salary/compare/result", handle(h.SalaryCompareResult, middleware.HTMXOnly))
	mux.Handle("GET /tools/visa", handle(h.VisaCalc))
	mux.Handle("GET /tools/visa/body", handle(h.VisaCalcBody, middleware.HTMXOnly))
	mux.Handle("GET /tools/visa/result", handle(h.VisaCalcResult, middleware.HTMXOnly))
	mux.Handle("POST /tools/visa/rules/fetch", handle(h.FetchVisaRules, middleware.HTMXOnly))
	mux.Handle("GET /tools/visa/rules", handle(h.VisaRules, middleware.HTMXOnly))
	mux.Handle("GET /tools/visa/rules/new", handle(h.NewVisaRule, middleware.HTMXOnly))
	mux.Handle("POST /tools/visa/rules", handle(h.CreateVisaRule, middleware.HTMXOnly))
	mux.Handle("GET /tools/visa/rules/{id}/edit", handle(h.EditVisaRule, middleware.HTMXOnly))
	mux.Handle("PUT /tools/visa/rules/{id}", handle(h.UpdateVisaRule, middleware.HTMXOnly))
	mux.Handle("DELETE /tools/visa/rules/{id}", handle(h.DeleteVisaRule, middleware.HTMXOnly))
	mux.Handle("GET /tools/visa/compare", handle(h.VisaCompare))
	mux.Handle("GET /tools/visa/compare/result", handle(h.VisaCompareResult, middleware.HTMXOnly))

	mux.Handle("GET /items", handle(h.Items))
	mux.Handle("GET /items/list", handle(h.ItemsList))
	mux.Handle("POST /items/delete", handle(h.DeleteItems, middleware.HTMXOnly))
	mux.Handle("POST /items/bulk-edit", handle(h.BulkEditItems, middleware.HTMXOnly))
	mux.Handle("POST /items/bulk-edit/pick/{field}", handle(h.ItemsBulkPicker, middleware.HTMXOnly))
	mux.Handle("GET /items/suggest", handlePubJSON(h.ItemSuggestions, middleware.Protected))
	mux.Handle("GET /items/categories", handle(h.ItemCategories))
	mux.Handle("GET /items/categories/new", handle(h.GetNewItemCategory))
	mux.Handle("POST /items/categories", handle(h.CreateItemCategory, middleware.HTMXOnly))
	mux.Handle("POST /items/categories/quick", handle(h.QuickCreateItemCategory))
	mux.Handle("GET /items/categories/{id}/edit", handle(h.GetEditItemCategory))
	mux.Handle("PUT /items/categories/{id}", handle(h.EditItemCategory, middleware.HTMXOnly))
	mux.Handle("DELETE /items/categories/{id}", handle(h.DeleteItemCategory, middleware.HTMXOnly))
	mux.Handle("GET /items/{id}/details", handle(h.ItemDetails))
	mux.Handle("GET /items/{id}/merchants", handle(h.ItemMerchants))
	mux.Handle("PUT /items/{id}/merchants/{cp}/rating", handle(h.SetItemMerchantRating, middleware.HTMXOnly))
	mux.Handle("PUT /item-notes/{id}", handle(h.SetItemNote))
	mux.Handle("GET /items/{id}/pick/category", handle(h.ItemCategoryPicker))
	mux.Handle("PUT /items/{id}/pick/category", handle(h.SetItemCategoryPick, middleware.HTMXOnly))
	mux.Handle("GET /item-pictures/{id}", handle(h.ItemImage))
	mux.Handle("PUT /item-pictures/{id}", handle(h.SetItemImage, middleware.HTMXOnly))
	mux.Handle("DELETE /item-pictures/{id}", handle(h.DeleteItemImage, middleware.HTMXOnly))
	mux.Handle("GET /items/{id}/edit", handle(h.GetEditItem))
	mux.Handle("PUT /items/{id}", handle(h.EditItem, middleware.HTMXOnly))
	mux.Handle("GET /items/{id}/merge", handle(h.GetMergeItem))
	mux.Handle("POST /items/{id}/merge", handle(h.MergeItem, middleware.HTMXOnly))
	mux.Handle("GET /items/{id}/split", handle(h.GetSplitItem))
	mux.Handle("POST /items/{id}/split", handle(h.SplitItem, middleware.HTMXOnly))
	mux.Handle("DELETE /items/{id}", handle(h.DeleteItem, middleware.HTMXOnly))

	mux.Handle("GET /currencies", handle(h.Currencies))
	mux.Handle("GET /currencies/{id}", handle(h.Currency))
	mux.Handle("PUT /currencies/{id}/show", handle(h.ChangeIsShownForCurrency(true)))
	mux.Handle("PUT /currencies/{id}/hide", handle(h.ChangeIsShownForCurrency(false)))
	mux.Handle("PUT /currencies/{id}/set-default", handle(h.SetDefaultCurrency))
	mux.Handle("PUT /currencies/{id}/unit", handle(h.SetCurrencyUnit))

	mux.Handle("POST /amount-inputs-with-currency/{id}", handle(h.AmountInputsWithCurrency))
	mux.Handle("POST /amount-inputs-with-account/{id}", handle(h.AmountInputsWithAccount))
	mux.Handle("POST /accounts-inputs/{id}", handle(h.AccountInputs))
	mux.Handle("POST /tx-inputs/{id}", handle(h.TxInputs))
	mux.Handle("POST /tx-inputs/switch/{id}", handle(h.TxInputsSwitch))

	mux.Handle("GET /oauth", handlePub(h.OAuth))
	mux.Handle("GET /oauth/cb", handlePub(h.OAuthCB))
	mux.Handle("POST /oauth/finish", handlePub(h.OAuthFinish))
	mux.Handle("POST /oauth/setup", handlePub(h.OAuthSetup))
	mux.Handle("GET /oauth/refresh-tokens", handlePub(h.RefreshTokens))
	mux.Handle("GET /oauth/mobile", handlePub(h.OAuthMobile))

	mux.Handle("POST /api/mobile/token", handlePubJSON(h.MobileToken))
	mux.Handle("POST /api/sms", handleDeviceJSON(h.IngestSMS, h.VerifyDevice))

	mux.Handle("GET /sms", handle(h.SMSPage))
	mux.Handle("POST /sms/retry", handle(h.RetryAllSMS))
	mux.Handle("POST /sms/ignore", handle(h.IgnoreAllSMS))
	mux.Handle("POST /sms/pair-transfers", handle(h.PairTransfers))
	mux.Handle("POST /sms/{id}/retry", handle(h.RetrySMS))
	mux.Handle("PUT /sms/{id}/ignore", handle(h.IgnoreSMS))
	mux.Handle("POST /sms/{id}/guess", handle(h.GuessSMSTemplate, middleware.HTMXOnly))

	mux.Handle("GET /sms/templates", handle(h.SMSTemplates))
	mux.Handle("POST /sms/templates", handle(h.CreateSMSTemplate))
	mux.Handle("GET /sms/templates/new", handle(h.NewSMSTemplate))
	mux.Handle("POST /sms/templates/sandbox", handle(h.SMSTemplateSandbox))
	mux.Handle("POST /sms/templates/preview", handle(h.PreviewSMSTemplate))
	mux.Handle("GET /sms/templates/{scope}/{id}/edit", handle(h.EditSMSTemplate))
	mux.Handle("PUT /sms/templates/{scope}/{id}", handle(h.UpdateSMSTemplate))
	mux.Handle("DELETE /sms/templates/{scope}/{id}", handle(h.DeleteSMSTemplate))

	mux.Handle("GET /welcome", handle(h.Welcome))
	mux.Handle("POST /welcome/region", handle(h.WelcomeRegion, middleware.HTMXOnly))
	mux.Handle("POST /welcome/accounts", handle(h.WelcomeAddAccount, middleware.HTMXOnly))
	mux.Handle("POST /welcome/balances", handle(h.WelcomeBalances, middleware.HTMXOnly))
	mux.Handle("POST /welcome/finish", handle(h.FinishWelcome, middleware.HTMXOnly))

	mux.Handle("GET /unlock", handlePub(h.UnlockPage))
	mux.Handle("POST /unlock", handlePub(h.Unlock))
	mux.Handle("POST /unlock/passkey/options", handlePubJSON(h.UnlockPasskeyOptions, middleware.HTMXOnly))
	mux.Handle("POST /unlock/passkey", handlePubJSON(h.UnlockPasskey, middleware.HTMXOnly))
	mux.Handle("GET /settings", handle(h.Settings))
	mux.Handle("GET /badge", handlePubJSON(h.BadgeCounts, middleware.Protected))
	mux.Handle("GET /push/key", handlePubJSON(h.PushKey, middleware.Protected))
	mux.Handle("PUT /push/subscription", handlePubJSON(h.Subscribe, middleware.Protected, middleware.HTMXOnly))
	mux.Handle("DELETE /push/subscription", handlePubJSON(h.Unsubscribe, middleware.Protected, middleware.HTMXOnly))
	mux.Handle("POST /push/dismissed", middleware.CorrelationID(middleware.RequestLogger(route_handler.JSONRouteHandler(h.PushDismissed))))
	mux.Handle("PUT /settings/profile", handle(h.SetProfile, middleware.HTMXOnly))
	mux.Handle("PUT /settings/region", handle(h.SetRegionSettings, middleware.HTMXOnly))
	mux.Handle("PUT /settings/month", handle(h.SetMonthStart, middleware.HTMXOnly))
	mux.Handle("PUT /settings/work", handle(h.SetWorkSettings, middleware.HTMXOnly))
	mux.Handle("PUT /settings/account", handle(h.SetDefaultAccountSettings, middleware.HTMXOnly))
	mux.Handle("PUT /settings/sms", handle(h.SetSMSSettings, middleware.HTMXOnly))
	mux.Handle("PUT /settings/ai", handle(h.SetAISettings, middleware.HTMXOnly))
	mux.Handle("GET /security", handle(h.Security))
	mux.Handle("POST /security/encryption", handle(h.EnableEncryption, middleware.HTMXOnly))
	mux.Handle("POST /security/encryption/disable", handle(h.DisableEncryption, middleware.HTMXOnly))
	mux.Handle("POST /security/password", handle(h.ChangeVaultPassword, middleware.HTMXOnly))
	mux.Handle("POST /security/recovery-code", handle(h.RegenerateRecoveryCode, middleware.HTMXOnly))
	mux.Handle("POST /security/sessions/lock-others", handle(h.LockOtherSessions, middleware.HTMXOnly))
	mux.Handle("POST /security/lock", handle(h.Lock, middleware.HTMXOnly))
	mux.Handle("POST /security/passkeys/options", handlePubJSON(h.PasskeyOptions, middleware.Protected, middleware.HTMXOnly))
	mux.Handle("POST /security/passkeys", handle(h.AddPasskey, middleware.HTMXOnly))
	mux.Handle("POST /security/passkeys/{id}/delete", handle(h.DeletePasskey, middleware.HTMXOnly))

	mux.Handle("PUT /devices/{id}/revoke", handle(h.RevokeDevice))
	mux.Handle("GET /reset", handle(h.ResetPage))
	mux.Handle("POST /reset", handle(h.Reset))

	mux.Handle("GET /import", handle(h.CSVImportPage))
	mux.Handle("POST /import", handle(h.UploadCSV, middleware.HTMXOnly))
	mux.Handle("GET /import/{id}", handle(h.CSVImport))
	mux.Handle("POST /import/{id}/preview", handle(h.PreviewCSVImport, middleware.HTMXOnly))
	mux.Handle("POST /import/{id}", handle(h.ImportCSV, middleware.HTMXOnly))

	mux.Handle("GET /backup", handle(h.BackupPage))
	mux.Handle("GET /backup/export", handle(h.ExportBackup))
	mux.Handle("POST /backup/import", handle(h.ImportBackup, middleware.HTMXOnly))
	mux.Handle("POST /backup/restore", handle(h.RestorePrevBackup, middleware.HTMXOnly))

	mux.Handle("GET /console", handle(h.Console))
	mux.Handle("GET /console/diagram", handle(h.ConsoleDiagram))
	mux.Handle("DELETE /console/questions/{id}", handle(h.DeleteConsoleQuestion, middleware.HTMXOnly))

	// Public: signing out of a locked database has no access token.
	mux.Handle("GET /signout", handlePub(h.Signout))
	mux.Handle("GET /avatar", handle(h.Avatar))

	mux.Handle("GET /admin/fx-rates", handle(h.AdminFxRates, middleware.Admin))
	mux.Handle("GET /admin/fx-rates/status", handle(h.AdminFxRatesStatus, middleware.Admin))
	mux.Handle("POST /admin/fx-rates/refresh", handle(h.RefreshFxRates, middleware.Admin))
	mux.Handle("GET /admin/cost-of-living/status", handle(h.AdminColStatus, middleware.Admin))
	mux.Handle("POST /admin/cost-of-living/refresh", handle(h.RefreshCostOfLiving, middleware.Admin))
	mux.Handle("GET /admin/tenants", handle(h.AdminTenants, middleware.Admin))
	mux.Handle("POST /admin/tenants/{id}/delete", handle(h.DeleteTenant, middleware.Admin))
	mux.Handle("GET /admin/ai", handle(h.AdminAI, middleware.Admin))
	mux.Handle("GET /admin/ai/limits", handle(h.AdminAILimits, middleware.Admin))
	mux.Handle("PUT /admin/ai/limits/{tenant}", handle(h.SetAILimits, middleware.Admin))
	// The page's old url.
	mux.Handle("GET /admin/receipts", handleHTTP(http.RedirectHandler("/admin/ai", http.StatusMovedPermanently), middleware.Admin))
	mux.Handle("GET /admin/logs", handle(h.AdminLogs, middleware.Admin))
	mux.Handle("GET /admin/logs/list", handle(h.AdminLogsList, middleware.Admin))
	// Go's profiles (go tool pprof on a downloaded /admin/debug/pprof/heap).
	// The index links its profiles by name, served by pprof.Handler.
	mux.Handle("GET /admin/debug/pprof/{$}", handleHTTP(http.HandlerFunc(pprof.Index), middleware.Admin))
	mux.Handle("GET /admin/debug/pprof/cmdline", handleHTTP(http.HandlerFunc(pprof.Cmdline), middleware.Admin))
	mux.Handle("GET /admin/debug/pprof/profile", handleHTTP(http.HandlerFunc(pprof.Profile), middleware.Admin))
	mux.Handle("GET /admin/debug/pprof/symbol", handleHTTP(http.HandlerFunc(pprof.Symbol), middleware.Admin))
	mux.Handle("GET /admin/debug/pprof/trace", handleHTTP(http.HandlerFunc(pprof.Trace), middleware.Admin))
	mux.Handle("GET /admin/debug/pprof/{name}", handleHTTP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pprof.Handler(r.PathValue("name")).ServeHTTP(w, r)
	}), middleware.Admin))

	static(mux, []string{
		"styles", "js", "images",
		"fonts", "icons", "favicons",
	}, "./web/public")
	// The service worker's scope is its own path, so it and the manifest are
	// served from the root.
	rootFile(mux, "sw.js", "text/javascript; charset=utf-8", "./web/public")
	rootFile(mux, "manifest.webmanifest", "application/manifest+json", "./web/public")
	// Images shared to the installed app (the manifest's share_target) are
	// taken by the service worker; without one controlling the page yet the
	// post lands here, opening the create form without the image.
	mux.Handle("POST /share-receipt", http.RedirectHandler("/transactions?new", http.StatusSeeOther))
	// Cached by the service worker for everyone: no auth/vault middlewares,
	// which could answer it with a redirect to sign in or unlock.
	mux.Handle("GET /offline", middleware.CorrelationID(middleware.RequestLogger(route_handler.RouteHandler(h.Offline))))

	brandIcons := http.StripPrefix("/brand-icons/", http.FileServerFS(brandicons.IconsFS()))
	// Not logged, like static(): the names tell a user's merchants.
	mux.Handle("GET /brand-icons/{path...}", middleware.CorrelationID(brandIcons))

	mux.Handle("/", handlePub(h.NotFound))

	return mux
}

func static(mux *http.ServeMux, paths []string, fspath string) {
	fileServer := http.StripPrefix("/", http.FileServer(http.Dir(fspath)))
	// Revalidated on every load (a 304 when unchanged), as their URLs aren't
	// versioned and browsers would otherwise keep serving stale scripts.
	// Font files are the exception: named after their content (Google Fonts'
	// names), a new version is a new url.
	fs := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/fonts/") && strings.HasSuffix(r.URL.Path, ".woff2") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		fileServer.ServeHTTP(w, r)
	})
	for _, prefix := range paths {
		// Not logged: asset noise, and brand icons' names tell a user's
		// merchants.
		mux.Handle(fmt.Sprintf("GET /%s/{path...}", prefix), middleware.CorrelationID(fs))
	}
}

// rootFile serves fspath/name at /name, revalidated like static.
func rootFile(mux *http.ServeMux, name, contentType, fspath string) {
	path := filepath.Join(fspath, name)
	fs := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("Content-Type", contentType)
		http.ServeFile(w, r, path)
	})
	mux.Handle("GET /"+name, middleware.CorrelationID(fs))
}

func handle(h handler.HandlerMethod, appendMiddlewares ...(func(http.Handler) http.Handler)) http.Handler {
	appendMiddlewares = append(appendMiddlewares, middleware.Protected)
	return handlePub(h, appendMiddlewares...)
}

// handleHTTP wraps a plain http.Handler in handle's middlewares.
func handleHTTP(h http.Handler, appendMiddlewares ...(func(http.Handler) http.Handler)) http.Handler {
	appendMiddlewares = append(appendMiddlewares, middleware.Protected)
	for i := len(appendMiddlewares) - 1; i >= 0; i-- {
		h = appendMiddlewares[i](h)
	}

	h = upkeep(h)
	h = badge(h)
	h = vault(h)
	h = deleted(h)
	h = auth(h)
	h = middleware.RequestLogger(h)
	h = middleware.CorrelationID(h)

	return h
}

func handlePubJSON(h handler.HandlerJSONMethod, appendMiddlewares ...(func(http.Handler) http.Handler)) http.Handler {
	var handler http.Handler = route_handler.JSONRouteHandler(h)

	for i := len(appendMiddlewares) - 1; i >= 0; i-- {
		handler = appendMiddlewares[i](handler)
	}

	handler = upkeep(handler)
	handler = badge(handler)
	handler = vault(handler)
	handler = deleted(handler)
	handler = auth(handler)
	handler = middleware.RequestLogger(handler)
	handler = middleware.CorrelationID(handler)

	return handler
}

func handleDeviceJSON(h handler.HandlerJSONMethod, verify middleware.DeviceVerifier) http.Handler {
	var handler http.Handler = route_handler.JSONRouteHandler(h)

	handler = upkeep(handler)
	handler = badge(handler)
	handler = middleware.DeviceAuth(verify)(handler)
	handler = middleware.RequestLogger(handler)
	handler = middleware.CorrelationID(handler)

	return handler
}

func handlePub(h handler.HandlerMethod, appendMiddlewares ...(func(http.Handler) http.Handler)) http.Handler {
	var handler http.Handler = route_handler.RouteHandler(h)

	for i := len(appendMiddlewares) - 1; i >= 0; i-- {
		handler = appendMiddlewares[i](handler)
	}

	handler = upkeep(handler)
	handler = badge(handler)
	handler = vault(handler)
	handler = deleted(handler)
	handler = auth(handler)
	handler = middleware.RequestLogger(handler)
	handler = middleware.CorrelationID(handler)

	return handler
}
