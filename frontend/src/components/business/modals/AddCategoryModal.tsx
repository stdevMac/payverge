"use client";

import React from "react";
import CategoryForm, { type CategoryFormProps } from "./CategoryForm";

interface AddCategoryModalProps extends CategoryFormProps {
  onAddCategory: () => void;
}

export default function AddCategoryModal({
  onAddCategory,
  ...form
}: AddCategoryModalProps) {
  const { tString } = form;
  return (
    <CategoryForm
      {...form}
      id="add-category-form"
      title={tString("categories.addCategory")}
      submitLabel={tString("buttons.createCategory")}
      discardTitle={tString("discard.category")}
      discardBody={tString("discard.typedLost")}
      suggestNames
      onSubmit={onAddCategory}
    />
  );
}
