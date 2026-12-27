package database

import "fmt"

// BillDiscountOrderNumbers returns the number the venue shows for each order a
// discount line of this bill came from, by order id. A bill without such lines
// costs no query.
func BillDiscountOrderNumbers(businessID uint, items []BillItem) (map[uint]string, error) {
	var ids []uint
	for _, item := range items {
		if item.ItemType == "discount" && item.OrderID != nil {
			ids = append(ids, *item.OrderID)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	var orders []struct {
		ID          uint
		OrderNumber string
	}
	if err := db.Model(&Order{}).Select("id", "order_number").
		Where("business_id = ? AND id IN ?", businessID, ids).Find(&orders).Error; err != nil {
		return nil, fmt.Errorf("failed to load the order numbers of the discounts: %w", err)
	}
	numbers := make(map[uint]string, len(orders))
	for _, order := range orders {
		numbers[order.ID] = order.OrderNumber
	}
	return numbers, nil
}
